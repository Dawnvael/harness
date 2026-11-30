package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type output struct {
	stdout, stderr string
	code           int
}

func (o output) detail() string { return strings.TrimSpace(fallback(o.stderr, o.stdout)) }
func run(ctx context.Context, dir string, env []string, bin string, argv ...string) (output, error) {
	cmd := exec.CommandContext(ctx, bin, argv...)
	if ctx.Done() != nil {
		// A descendant may keep the captured pipes open after the proof exits.
		cmd.WaitDelay = time.Second
	}
	cmd.Dir = dir
	cmd.Env = env
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	r := output{stdout: out.String(), stderr: errOut.String()}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	var ex *exec.ExitError
	if errors.As(err, &ex) {
		r.code = ex.ExitCode()
		return r, nil
	}
	if err != nil {
		return r, fmt.Errorf("Failed to start %s: %w", filepath.Base(bin), err)
	}
	return r, nil
}
func checked(dir, bin string, argv ...string) (string, error) {
	r, err := run(context.Background(), dir, nil, bin, argv...)
	if err != nil {
		return "", err
	}
	if r.code != 0 {
		return "", fmt.Errorf("%s %s failed: %s", filepath.Base(bin), strings.Join(argv[:min(2, len(argv))], " "), r.detail())
	}
	return strings.TrimSpace(r.stdout), nil
}
func Backend(exe, name string) string {
	if name == "bd" || name == "hc" {
		if v := os.Getenv("HV_" + strings.ToUpper(name)); v != "" {
			return v
		}
		file := name
		if runtime.GOOS == "windows" {
			file += ".exe"
		}
		if dir := BundleDir(exe); dir != "" {
			bundled := filepath.Join(dir, file)
			if regular(bundled) {
				return bundled
			}
		}
	}
	return name
}

func BundleDir(exe string) string {
	if exe == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir := filepath.Join(filepath.Dir(exe), "libexec")
	if directory(dir) {
		return dir
	}
	return ""
}

type issue struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Status          string            `json:"status"`
	Description     string            `json:"description"`
	Acceptance      string            `json:"acceptance_criteria"`
	CloseReason     string            `json:"close_reason"`
	Labels          []string          `json:"labels"`
	Meta            Data              `json:"metadata"`
	ParentID        string            `json:"parent"`
	DependencyCount *int              `json:"dependency_count"`
	Dependencies    []issueDependency `json:"dependencies"`
}

type issueDependency struct {
	ID          string `json:"id"`
	Type        string `json:"dependency_type"`
	Status      string `json:"status"`
	DependsOnID string `json:"depends_on_id"`
	RawType     string `json:"type"`
}

func (i issue) get(key string) string { return str(i.Meta["hv_"+key]) }
func (i issue) has(label string) bool { return slices.Contains(i.Labels, label) }
func (i issue) role() string {
	for _, l := range i.Labels {
		if v, ok := strings.CutPrefix(l, "role:"); ok {
			return v
		}
	}
	return ""
}

// New records use an ASCII separator; older ledgers used a fullwidth colon.
func (i issue) closedWith(kind string) bool {
	return strings.HasPrefix(i.CloseReason, kind+":") || strings.HasPrefix(i.CloseReason, kind+"\uff1a")
}

func (i issue) blockers() []string {
	var ids []string
	for _, d := range i.Dependencies {
		if d.Type == "blocks" && d.Status != "closed" {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

type ledger struct {
	dir, bin string
	private  bool
}

func privateBeadsEnv(env []string) []string {
	return slices.DeleteFunc(env, func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		return strings.HasPrefix(key, "BEADS_") || strings.HasPrefix(key, "BD_") ||
			key == "GIT_DIR" || key == "GIT_WORK_TREE" || key == "GIT_COMMON_DIR" || key == "GIT_INDEX_FILE"
	})
}

func (b ledger) exec(dir string, args ...string) (string, error) {
	if !b.private {
		return checked(dir, b.bin, args...)
	}
	r, err := run(context.Background(), dir, privateBeadsEnv(os.Environ()), b.bin, args...)
	if err != nil {
		return "", err
	}
	if r.code != 0 {
		return "", fmt.Errorf("bd %s failed (%d): %s", args[0], r.code, r.detail())
	}
	return strings.TrimSpace(r.stdout), nil
}

func (b ledger) bootstrap(args ...string) (string, error) { return b.exec(b.dir, args...) }
func (b ledger) call(args ...string) (string, error) {
	dir := ""
	if b.private {
		dir = b.dir
	}
	return b.exec(dir, append([]string{"-C", b.dir}, args...)...)
}
func (b ledger) query(out any, args ...string) error {
	s, err := b.call(append(args, "--json")...)
	if err != nil {
		return err
	}
	if s == "" {
		s = "[]"
	}
	if err := json.Unmarshal([]byte(s), out); err != nil {
		return fmt.Errorf("Beads returned invalid JSON: %w", err)
	}
	return nil
}
func (b ledger) show(id string) (issue, error) {
	if !safeID(id) {
		return issue{}, fmt.Errorf("Invalid node ID: %q", id)
	}
	var msg json.RawMessage
	if err := b.query(&msg, "show", id); err != nil {
		return issue{}, err
	}
	var r issue
	if len(msg) > 0 && msg[0] == '[' {
		var result []issue
		if err := json.Unmarshal(msg, &result); err != nil {
			return r, err
		}
		if len(result) > 0 {
			r = result[0]
		}
	} else if err := json.Unmarshal(msg, &r); err != nil {
		return r, err
	}
	if r.ID == "" {
		return r, fmt.Errorf("Bead %s not found", id)
	}
	return r, nil
}

// showMany reads full issue records, not list projections. A successful batch
// may omit missing IDs; callers must check that each record they use is present.
func (b ledger) showMany(ids []string) (map[string]issue, error) {
	for _, id := range ids {
		if !safeID(id) || strings.HasPrefix(id, "-") {
			return nil, fmt.Errorf("Invalid node ID: %q", id)
		}
	}
	out := make(map[string]issue, len(ids))
	for start := 0; start < len(ids); start += 40 {
		batch := ids[start:min(start+40, len(ids))]
		if len(batch) == 1 {
			row, err := b.show(batch[0])
			if err != nil {
				return nil, err
			}
			if row.ID != batch[0] {
				return nil, fmt.Errorf("Beads returned %s for %s", row.ID, batch[0])
			}
			out[row.ID] = row
			continue
		}
		var rows []issue
		if err := b.query(&rows, append([]string{"show"}, batch...)...); err != nil {
			return nil, err
		}
		for _, row := range rows {
			if !slices.Contains(batch, row.ID) || out[row.ID].ID != "" {
				return nil, fmt.Errorf("Beads returned an unexpected issue in batch: %q", row.ID)
			}
			out[row.ID] = row
		}
	}
	return out, nil
}

func (b ledger) children(id string) ([]issue, error) {
	var rows []issue
	err := b.query(&rows, "children", id)
	return rows, err
}
func (b ledger) list(status string, labels ...string) ([]issue, error) {
	args := []string{"list", "--status", fallback(status, "open,in_progress,blocked"), "--limit", "0"}
	for _, l := range labels {
		args = append(args, "--label", l)
	}
	var rows []issue
	err := b.query(&rows, args...)
	return rows, err
}
func (b ledger) create(title, kind, parent, description, acceptance string, labels, blockedBy []string, meta Data) (string, error) {
	args := []string{"create", "-t", kind, "--silent"}
	if parent != "" {
		args = append(args, "--parent", parent, "--no-inherit-labels")
	}
	if len(labels) > 0 {
		args = append(args, "-l", strings.Join(labels, ","))
	}
	if len(blockedBy) > 0 {
		deps := make([]string, 0, len(blockedBy))
		for _, id := range blockedBy {
			deps = append(deps, "blocked-by:"+id)
		}
		args = append(args, "--deps", strings.Join(deps, ","))
	}
	if description != "" {
		args = append(args, "-d", description)
	}
	if acceptance != "" {
		args = append(args, "--acceptance", acceptance)
	}
	if len(meta) > 0 {
		raw, err := json.Marshal(meta)
		if err != nil {
			return "", err
		}
		args = append(args, "--metadata", string(raw))
	}
	s, err := b.call(append(args, "--", title)...)
	if err != nil {
		return "", err
	}
	lines := textLines(s)
	id := strings.TrimSpace(lines[len(lines)-1])
	if !safeID(id) {
		return "", errors.New("bd create did not return a valid ID")
	}
	return id, nil
}

type change struct {
	status, note, acceptance string
	labels                   []string
	meta                     Data
}

func (b ledger) update(id string, c change) error {
	args := []string{"update", id, "-q"}
	if c.status != "" {
		args = append(args, "--status", c.status)
	}
	if c.note != "" {
		args = append(args, "--append-notes", c.note)
	}
	if c.acceptance != "" {
		args = append(args, "--acceptance", c.acceptance)
	}
	for _, l := range c.labels {
		args = append(args, "--add-label", l)
	}
	if len(c.meta) > 0 {
		raw, err := json.Marshal(c.meta)
		if err != nil {
			return err
		}
		args = append(args, "--metadata", string(raw))
	}
	_, err := b.call(args...)
	return err
}
func (b ledger) close(id, why string, force bool) error {
	args := []string{"close", id, "--reason", why, "-q"}
	if force {
		args = append(args, "--force")
	}
	_, err := b.call(args...)
	return err
}
func (b ledger) block(id, blocker string) error {
	_, err := b.call("dep", "add", id, blocker, "-q")
	return err
}

type terminal struct {
	Address string `json:"address"`
	Name    string `json:"name"`
	State   string `json:"state"`
}
type sessionRuntime struct{ bin string }

func (h sessionRuntime) call(args ...string) (string, error) { return checked("", h.bin, args...) }
func (h sessionRuntime) query(out any, args ...string) error {
	s, err := h.call(args...)
	if err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(s), out); err != nil {
		return fmt.Errorf("The runtime returned an invalid result: %w", err)
	}
	return nil
}
func labelArgs(args []string, labels ...string) []string {
	for _, label := range labels {
		args = append(args, "--label", label)
	}
	return args
}
func (h sessionRuntime) launch(name, dir string, argv, labels []string) (terminal, error) {
	var t terminal
	args := labelArgs([]string{"run", "--bg", "--json", "--name", name, "--cwd", dir}, labels...)
	s, err := h.call(append(append(args, "--"), argv...)...)
	if err != nil {
		return t, err
	}
	lines := textLines(s)
	err = json.Unmarshal([]byte(lines[len(lines)-1]), &t)
	if err == nil && t.Address == "" {
		err = errors.New("The runtime did not return a session address")
	}
	return t, err
}
func (h sessionRuntime) terminals(all bool, labels ...string) ([]terminal, error) {
	var out struct {
		Terminals []terminal `json:"terminals"`
	}
	args := []string{"ls", "--json"}
	if all {
		args = append(args, "--all")
	}
	err := h.query(&out, labelArgs(args, labels...)...)
	if !all {
		out.Terminals = slices.DeleteFunc(out.Terminals, func(t terminal) bool { return t.State != "live" })
	}
	return out.Terminals, err
}
func (h sessionRuntime) kill(address string) {
	_, _ = h.call("kill", address, "--json")
	_, _ = h.call("rm", address, "--json")
}
func (h sessionRuntime) send(address, text string) bool {
	_, err := h.call("send", address, text, "--json")
	return err == nil
}
func git(dir string, args ...string) (string, error) { return checked(dir, "git", args...) }
func gitExit(dir string, args ...string) (output, error) {
	return run(context.Background(), dir, nil, "git", args...)
}
func hasBranch(dir, b string) bool {
	r, err := gitExit(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+b)
	return err == nil && r.code == 0
}
func ensureWorktree(project, where, b, base string) error {
	if exists(where) {
		s, err := git(where, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return err
		}
		if s != b {
			return fmt.Errorf("%s already exists on branch %s, not %s", where, s, b)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(where), 0755); err != nil {
		return err
	}
	args := []string{"worktree", "add"}
	if hasBranch(project, b) {
		args = append(args, where, b)
	} else {
		args = append(args, "-b", b, where, base)
	}
	_, err := git(project, args...)
	return err
}

// gitAncestor distinguishes a missing ancestor from a failed Git query.
func gitAncestor(dir, ancestor, head string) (bool, error) {
	r, err := gitExit(dir, "merge-base", "--is-ancestor", ancestor, head)
	if err != nil {
		return false, err
	}
	switch r.code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("git merge-base failed: %s", r.detail())
	}
}

func mergeHead(dir string) (string, error) {
	r, err := gitExit(dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	if err != nil {
		return "", err
	}
	switch r.code {
	case 0:
		return strings.TrimSpace(r.stdout), nil
	case 1:
		return "", nil
	default:
		return "", fmt.Errorf("git rev-parse MERGE_HEAD failed: %s", r.detail())
	}
}

func mergeCommit(target, branch, commit string) error {
	before, err := mergeHead(target)
	if err != nil {
		return err
	}
	if before != "" {
		return &Outcome{Conflict, "The parent worktree already has a merge in progress; finish or abort it before running hv merge"}
	}
	r, err := gitExit(target, "merge", "--no-ff", "--no-edit", commit)
	if err != nil || r.code == 0 {
		return err
	}
	why := fmt.Sprintf("Could not merge %s: %s", branch, shorten(r.detail(), 400))
	after, err := mergeHead(target)
	if err != nil {
		why += "; could not check merge state: " + err.Error()
	} else if after == commit {
		if _, err := git(target, "merge", "--abort"); err != nil {
			why += "; could not abort this merge: " + err.Error()
		}
	} else if after != "" {
		why += "; left the other merge untouched"
	}
	return &Outcome{Conflict, why}
}

func cleanupMergedWorktree(target, where, branch, merged string) error {
	tip, err := git(target, "rev-parse", "--verify", "refs/heads/"+branch)
	if err != nil {
		return err
	}
	if tip != merged {
		return fmt.Errorf("Branch %s advanced after merge; left its worktree and branch intact", branch)
	}
	return removeWorktree(target, where, branch, false)
}

// In merge cleanup, run branch -d from the receiving worktree, not main.
func removeWorktree(from, where, b string, force bool) error {
	if exists(where) {
		args := []string{"worktree", "remove"}
		if force {
			args = append(args, "--force")
		}
		if _, err := git(from, append(args, where)...); err != nil {
			return err
		}
	}
	if b != "" && hasBranch(from, b) {
		op := "-d"
		if force {
			op = "-D"
		}
		_, err := git(from, "branch", op, "--", b)
		return err
	}
	return nil
}
func detectProject() (string, error) {
	if v := os.Getenv("HV_PROJECT"); v != "" {
		return canonical(v)
	}
	p, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for here := p; ; here = filepath.Dir(here) {
		if _, err := os.Lstat(filepath.Join(here, filepath.FromSlash(workspaceFile))); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return "", err
			}
			return canonical(here)
		}
		if filepath.Dir(here) == here {
			break
		}
	}
	common, err := git(p, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("%s is not in a Git repository: %w", p, err)
	}
	return filepath.Dir(common), nil
}
