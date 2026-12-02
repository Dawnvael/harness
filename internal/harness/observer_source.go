package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/safeopen"
)

const (
	observationBudget = 10 * time.Second
	commandBudget     = 3 * time.Second
	backendBytes      = 8 << 20
	materialBytes     = 16 << 10
)

// OpenObserver binds to the same project as the CLI, without loading write
// policy, taking the write lock or initializing a project or runtime.
func OpenObserver(exe string, runtime, excerpts bool) (*Observer, error) {
	project, err := detectProject()
	if err != nil {
		return nil, err
	}
	project, err = canonical(project)
	if err != nil {
		return nil, err
	}
	meta, err := readObserverIdentity(project)
	if err != nil {
		return nil, err
	}
	return newObserver(exe, project, meta, runtime, excerpts), nil
}

type observerIdentity struct{ ID, Mode string }

func readObserverIdentity(project string) (observerIdentity, error) {
	f, err := (localMapFiles{project}).open(filepath.Join(".harness", "project.json"), false)
	if errors.Is(err, fs.ErrNotExist) {
		return observerIdentity{}, errors.New("Run hv init first in the target project")
	}
	if err != nil {
		return observerIdentity{}, fmt.Errorf("Read project identity: %w", err)
	}
	defer f.Close()
	var meta observerIdentity
	if err := json.NewDecoder(io.LimitReader(f, 16<<10)).Decode(&meta); err != nil || !mapID(meta.ID) {
		return observerIdentity{}, errors.New("project.json does not contain a valid project ID")
	}
	if meta.Mode == "" {
		meta.Mode = "single-repo"
	}
	if meta.Mode != "single-repo" && meta.Mode != "workspace" {
		return observerIdentity{}, errors.New("project.json does not contain a valid project mode")
	}
	return meta, nil
}

func newObserver(exe, project string, meta observerIdentity, runtime, excerpts bool) *Observer {
	ledgerDir := project
	if meta.Mode == "workspace" {
		ledgerDir = workspaceLedger(project)
	}
	cmd := &mapProcess{slots: make(chan struct{}, 4), dir: ledgerDir, privateLedger: meta.Mode == "workspace"}
	o := &Observer{
		project: MapProject{meta.ID, filepath.Base(project)},
		ledger:  cliMapLedger{cmd, Backend(exe, "bd")}, files: localMapFiles{project}, excerpts: excerpts,
	}
	if runtime {
		o.runtime = cliMapRuntime{cmd, Backend(exe, "hc"), meta.ID}
	}
	return o
}

type mapProcess struct {
	slots         chan struct{}
	dir           string
	privateLedger bool
}

type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.max-b.Len() {
		return 0, errors.New("backend output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func (p *mapProcess) query(ctx context.Context, bin string, dest any, args ...string) (string, error) {
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return "", unavailable(ctx.Err())
	}
	ctx, cancel := context.WithTimeout(ctx, commandBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = p.dir
	cmd.WaitDelay = 250 * time.Millisecond
	// Don't pass the observer's HTTP credential to project subprocesses.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(entry string) bool {
		k, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(k, "HV_SERVE_TOKEN")
	})
	if p.privateLedger {
		cmd.Env = privateBeadsEnv(cmd.Env)
	}
	stdout := &limitedBuffer{max: backendBytes}
	stderr := &limitedBuffer{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return stderr.String(), unavailable(err)
	}
	if err := json.Unmarshal(stdout.Bytes(), dest); err != nil {
		return stderr.String(), unavailable(err)
	}
	return stderr.String(), nil
}

type cliMapLedger struct {
	proc *mapProcess
	bin  string
}

func (b cliMapLedger) query(ctx context.Context, dest any, args ...string) (string, error) {
	return b.proc.query(ctx, b.bin, dest, append([]string{"-C", b.proc.dir, "--readonly", "--json"}, args...)...)
}

func (b cliMapLedger) list(ctx context.Context, filters ...string) ([]issue, error) {
	var rows []issue
	_, err := b.query(ctx, &rows, append([]string{"list", "--all", "--limit", "0"}, filters...)...)
	return rows, err
}

func (b cliMapLedger) needs(ctx context.Context) ([]issue, error) {
	return b.list(ctx, "--label", "hv:need")
}

func (b cliMapLedger) children(ctx context.Context, id string) ([]issue, error) {
	if !mapID(id) {
		return nil, ErrMapInvalid
	}
	return b.list(ctx, "--parent", id, "--label", "hv:node")
}

func (b cliMapLedger) decisions(ctx context.Context, need string) ([]issue, error) {
	if need == "" {
		var rows []issue
		_, err := b.query(ctx, &rows, "list", "--limit", "0", "--label", "hv:decision")
		return rows, err
	}
	if !mapID(need) {
		return nil, ErrMapInvalid
	}
	return b.list(ctx, "--label", "hv:decision", "--label", "need:"+need)
}

func (b cliMapLedger) rows(ctx context.Context, ids []string) (map[string]issue, error) {
	out := make(map[string]issue, len(ids))
	for start := 0; start < len(ids); start += 40 {
		chunk := ids[start:min(start+40, len(ids))]
		for _, id := range chunk {
			if !mapID(id) {
				return out, ErrMapInvalid
			}
		}
		rows, err := b.list(ctx, "--id", strings.Join(chunk, ","))
		if err != nil {
			return out, err
		}
		for _, row := range rows {
			if slices.Contains(chunk, row.ID) {
				out[row.ID] = row
			}
		}
	}
	return out, nil
}

// Normal lists include raw edges on current Beads. Use the dependency command
// only when an adapter returns counts without edges. Never call `bd show`:
// on some Beads versions it updates the user's last-touched selection.
func (b cliMapLedger) dependencies(ctx context.Context, ids []string) (map[string][]issueDependency, error) {
	out := make(map[string][]issueDependency, len(ids))
	for start := 0; start < len(ids); start += 40 {
		chunk := ids[start:min(start+40, len(ids))]
		for _, id := range chunk {
			if !mapID(id) {
				return out, ErrMapInvalid
			}
		}
		if len(chunk) == 1 {
			var edges []issueDependency
			stderr, err := b.query(ctx, &edges, "dep", "list", "--type", "blocks", chunk[0])
			if err != nil {
				return out, err
			}
			out[chunk[0]] = edges
			if strings.Contains(stderr, "warning:") {
				return out, ErrMapUnavailable
			}
			continue
		}
		var edges []struct {
			IssueID string `json:"issue_id"`
			issueDependency
		}
		stderr, err := b.query(ctx, &edges, append([]string{"dep", "list", "--type", "blocks"}, chunk...)...)
		if err != nil {
			return out, err
		}
		for _, id := range chunk {
			out[id] = []issueDependency{}
		}
		for _, edge := range edges {
			if !slices.Contains(chunk, edge.IssueID) || !mapReferenceID(edge.DependsOnID) || edge.RawType != "blocks" {
				return out, ErrMapUnavailable
			}
			out[edge.IssueID] = append(out[edge.IssueID], issueDependency{ID: edge.DependsOnID, Type: edge.RawType})
		}
		if strings.Contains(stderr, "warning:") {
			return out, ErrMapUnavailable
		}
	}
	return out, nil
}

type cliMapRuntime struct {
	proc    *mapProcess
	bin     string
	project string
}

func (h cliMapRuntime) live(ctx context.Context, node string) ([]terminal, error) {
	var result struct {
		Terminals []terminal `json:"terminals"`
	}
	_, err := h.proc.query(ctx, h.bin, &result, "ls", "--json", "--label", "hv=1", "--label", "project="+h.project, "--label", "bead="+node)
	return result.Terminals, err
}

type runtimeMapping struct {
	Address   string `json:"address"`
	AttemptID string `json:"attempt_id"`
	Started   int64  `json:"started"`
	Tool      string `json:"tool"`
	Persona   string `json:"persona"`
}

func (o *Observer) runtimeState(ctx context.Context, i issue, m *ObservationMeta) MapRuntime {
	if i.get("taken_by") != "" {
		return MapRuntime{State: "taken"}
	}
	rt, err := o.files.mapping(i.ID)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if i.Status == "open" || i.Status == "blocked" {
				return MapRuntime{State: "unassigned"}
			}
		} else {
			m.source("runtime_mapping", false)
		}
		return MapRuntime{State: "unknown"}
	}
	if a, tracked := currentAttempt(i); tracked && rt.AttemptID != a.ID {
		m.source("runtime_mapping", false)
		return MapRuntime{State: "unknown"}
	}
	out := MapRuntime{State: "unknown", Tool: rt.Tool, Persona: rt.Persona}
	if rt.Started > 0 {
		started := time.Unix(rt.Started, 0).UTC()
		out.StartedAt = &started
	}
	if o.runtime == nil || rt.Address == "" {
		return out
	}
	terms, err := o.runtime.live(ctx, i.ID)
	m.source("hc", err == nil)
	if err != nil {
		return out
	}
	live := slices.DeleteFunc(terms, func(t terminal) bool { return t.State != "live" })
	switch {
	case len(live) == 0:
		out.State = "not_live"
	case len(live) == 1 && live[0].Address == rt.Address:
		out.State = "live"
	}
	return out
}

type localMapFiles struct{ project string }

func mapHome(id string) string {
	return filepath.Join(append([]string{".harness", "agents"}, strings.Split(id, ".")...)...)
}

// safeopen anchors traversal at the trusted project root. Lstat additionally
// rejects symlinks that are already present; it is not relied on for containment
// against a concurrent rename. Only generated relative names reach this code.
func (f localMapFiles) open(rel string, dir bool) (*os.File, error) {
	p := f.project
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		p = filepath.Join(p, part)
		info, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() && !info.Mode().IsRegular() {
			return nil, ErrMapUnavailable
		}
	}
	var file *os.File
	var err error
	if dir {
		file, err = openMapDir(f.project, rel)
	} else {
		file, err = safeopen.OpenFileBeneath(f.project, rel, mapReadFlags, 0)
	}
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || (dir && !info.IsDir()) || (!dir && !info.Mode().IsRegular()) {
		_ = file.Close()
		return nil, ErrMapUnavailable
	}
	return file, nil
}

func (f localMapFiles) mapping(id string) (runtimeMapping, error) {
	var rt runtimeMapping
	file, err := f.open(filepath.Join(mapHome(id), "runtime.json"), false)
	if err != nil {
		return rt, err
	}
	defer file.Close()
	return rt, json.NewDecoder(io.LimitReader(file, materialBytes)).Decode(&rt)
}

func materialRef(key string) (EvidenceRef, bool) {
	switch key {
	case "current-report":
		return EvidenceRef{Key: key, Kind: "report"}, true
	case "proof-log":
		return EvidenceRef{Key: key, Kind: "verification"}, true
	}
	s, ok := strings.CutPrefix(key, "archived-report-")
	if !ok || len(s) == 0 || len(s) > 9 {
		return EvidenceRef{}, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || strconv.Itoa(n) != s {
		return EvidenceRef{}, false
	}
	return EvidenceRef{Key: key, Kind: "report", Archive: true}, true
}

func evidencePath(ref EvidenceRef) string {
	switch ref.Key {
	case "current-report":
		if ref.AttemptID != "" {
			return filepath.Join(attemptDir("", ref.AttemptID), "report.md")
		}
		return "report.md"
	case "proof-log":
		return "proof.log"
	default:
		return filepath.Join("attempts", strings.TrimPrefix(ref.Key, "archived-report-")+".md")
	}
}

func (f localMapFiles) index(id string, current EvidenceRef) ([]EvidenceRef, string, bool) {
	home := mapHome(id)
	refs := []EvidenceRef{}
	availability, complete := "absent", true
	for _, ref := range []EvidenceRef{current, {Key: "proof-log", Kind: "verification"}} {
		k := ref.Key
		if k == "" {
			continue
		}
		file, err := f.open(filepath.Join(home, evidencePath(ref)), false)
		if err == nil {
			file.Close()
			refs = append(refs, ref)
			if k == "current-report" {
				availability = "present"
			}
		} else if ref.AttemptID != "" || !errors.Is(err, fs.ErrNotExist) {
			complete = false
			if k == "current-report" {
				availability = "unknown"
			}
		}
	}
	dir, err := f.open(filepath.Join(home, "attempts"), true)
	if err != nil {
		return refs, availability, complete && errors.Is(err, fs.ErrNotExist)
	}
	defer dir.Close()
	entries, err := dir.Readdir(257)
	complete = complete && (err == nil || errors.Is(err, io.EOF)) && len(entries) < 257
	archived := []int{}
	for _, entry := range entries[:min(256, len(entries))] {
		stem, ok := strings.CutSuffix(entry.Name(), ".md")
		if ref, valid := materialRef("archived-report-" + stem); ok && valid && entry.Mode().IsRegular() {
			n, _ := strconv.Atoi(strings.TrimPrefix(ref.Key, "archived-report-"))
			archived = append(archived, n)
		}
	}
	slices.Sort(archived)
	for _, n := range archived {
		ref, _ := materialRef("archived-report-" + strconv.Itoa(n))
		refs = append(refs, ref)
	}
	return refs, availability, complete
}

func (f localMapFiles) read(node string, ref EvidenceRef) (string, bool, error) {
	file, err := f.open(filepath.Join(mapHome(node), evidencePath(ref)), false)
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	truncated := false
	if ref.Kind == "verification" {
		info, err := file.Stat()
		if err != nil {
			return "", false, err
		}
		if info.Size() > materialBytes {
			if _, err := file.Seek(-materialBytes, io.SeekEnd); err != nil {
				return "", false, err
			}
			truncated = true
		}
	}
	b, err := io.ReadAll(io.LimitReader(file, materialBytes+1))
	truncated = truncated || len(b) > materialBytes
	return strings.ToValidUTF8(string(b[:min(materialBytes, len(b))]), "�"), truncated, err
}

func (o *Observer) Evidence(ctx context.Context, need, node, key string) (Observation[MapEvidence], error) {
	ctx, cancel := context.WithTimeout(ctx, observationBudget)
	defer cancel()
	ref, ok := materialRef(key)
	if !ok {
		return Observation[MapEvidence]{}, ErrMapInvalid
	}
	i, _, _, _, err := o.resolveNode(ctx, need, node)
	if err != nil {
		return Observation[MapEvidence]{}, err
	}
	out := observe(MapEvidence{EvidenceRef: ref, NodeID: node, Binding: "node_only", Excerpt: MapExcerpt{State: "disabled"}})
	if a, tracked := currentAttempt(i); tracked {
		if key == "current-report" {
			s, submitted := currentSubmission(i, a)
			if !submitted {
				return Observation[MapEvidence]{}, ErrMapNotFound
			}
			ref.AttemptID = a.ID
			out.Data.EvidenceRef, out.Data.Binding = ref, "attempt"
			out.Data.Report = &EvidenceReport{publicVerdict(s.Verdict), publicProofKinds(s.ProofKind), publicMeaning(s.Meaning)}
			if !s.Material {
				out.Data.Excerpt.State = "absent"
				return out, nil
			}
		}
		if !o.excerpts {
			return out, nil
		}
	}
	if hasTrackedAttempt(i) && key == "current-report" && ref.AttemptID == "" {
		return Observation[MapEvidence]{}, ErrMapUnavailable
	}
	if !o.excerpts { // Legacy Markdown is not a metadata source in this mode.
		if verdict := publicVerdict(i.get("verdict")); key == "current-report" && verdict != "" {
			out.Data.Report = &EvidenceReport{Verdict: verdict}
			return out, nil
		}
		return Observation[MapEvidence]{}, ErrMapNotFound
	}
	text, clipped, err := o.files.read(node, ref)
	if ref.AttemptID == "" && errors.Is(err, fs.ErrNotExist) {
		return Observation[MapEvidence]{}, ErrMapNotFound
	}
	out.Meta.source("materials", err == nil)
	if ref.Kind == "report" && out.Data.Report == nil && err == nil {
		if r, parseErr := parseReport(text); parseErr == nil {
			kind, _, _ := parseMeaning(r.Meaning)
			proof, _ := parseProof(r.Proof)
			out.Data.Report = &EvidenceReport{publicVerdict(r.Verdict), proof.kind, kind}
		}
	}
	if o.excerpts {
		if err != nil {
			out.Data.Excerpt.State = "unavailable"
		} else {
			// Renderers also treat this as plain text. Strip non-printable
			// control characters except line breaks and tabs for log readability.
			text = strings.Map(func(r rune) rune {
				if r < 32 && r != '\n' && r != '\r' && r != '\t' || r >= 0x7f && r <= 0x9f {
					return -1
				}
				return r
			}, text)
			out.Data.Excerpt = MapExcerpt{"available", text, clipped}
		}
	}
	return out, nil
}

const (
	observationTTL     = 2 * time.Second
	observationStale   = time.Minute
	observationEntries = 48
)

type cacheValue[T any] struct {
	result Observation[T]
	readAt time.Time
}

type mapFlight[T any] struct {
	done   chan struct{}
	result Observation[T]
	err    error
}

type observationCache[T any] struct {
	mu      sync.Mutex
	values  map[string]cacheValue[T]
	flights map[string]*mapFlight[T]
}

func (c *observationCache[T]) get(ctx context.Context, key string, read func(context.Context) (Observation[T], error)) (Observation[T], error) {
	c.mu.Lock()
	cached, ok := c.values[key]
	if ok && time.Since(cached.readAt) <= observationTTL {
		c.mu.Unlock()
		return cached.result, nil
	}
	f := c.flights[key]
	if f == nil {
		if len(c.flights) >= 8 {
			c.mu.Unlock()
			return Observation[T]{}, ErrMapUnavailable
		}
		if c.flights == nil {
			c.flights = make(map[string]*mapFlight[T])
		}
		f = &mapFlight[T]{done: make(chan struct{})}
		c.flights[key] = f
		go c.refresh(f, key, cached, read)
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		return f.result, f.err
	case <-ctx.Done():
		return Observation[T]{}, ErrMapUnavailable
	}
}

func (c *observationCache[T]) refresh(f *mapFlight[T], key string, cached cacheValue[T], read func(context.Context) (Observation[T], error)) {
	ctx, cancel := context.WithTimeout(context.Background(), observationBudget)
	defer cancel()
	result, err := read(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	defer close(f.done)
	defer delete(c.flights, key)
	if err == nil {
		if c.values == nil {
			c.values = make(map[string]cacheValue[T])
		}
		if len(c.values) >= observationEntries {
			var oldest string
			for id, value := range c.values {
				if oldest == "" || value.readAt.Before(c.values[oldest].readAt) {
					oldest = id
				}
			}
			delete(c.values, oldest)
		}
		c.values[key] = cacheValue[T]{result, time.Now()}
	} else if errors.Is(err, ErrMapNotFound) {
		delete(c.values, key)
	} else if !cached.readAt.IsZero() && time.Since(cached.readAt) <= observationStale {
		result = cached.result
		result.Meta.Sources = make(map[string]ObservationSource, len(cached.result.Meta.Sources))
		for name, source := range cached.result.Meta.Sources {
			if source.State == "fresh" {
				source.State = "stale"
			}
			result.Meta.Sources[name] = source
		}
		err = nil
	}
	f.result, f.err = result, err
}

func publicMeaning(s string) string {
	switch s {
	case "unchanged", "need", "data":
		return s
	}
	return ""
}
