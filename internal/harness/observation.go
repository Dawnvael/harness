package harness

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

var (
	ErrMapInvalid     = errors.New("invalid map resource")
	ErrMapNotFound    = errors.New("map resource not found")
	ErrMapUnavailable = errors.New("map source unavailable")
)

type Observation[T any] struct {
	Data T               `json:"data"`
	Meta ObservationMeta `json:"meta"`
}

type ObservationMeta struct {
	ObservedAt time.Time                    `json:"observed_at"`
	Sources    map[string]ObservationSource `json:"sources"`
}

type ObservationSource struct {
	State         string     `json:"state"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
}

type MapProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type NeedSummary struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	NeedLine     string   `json:"need_line,omitempty"`
	LedgerStatus string   `json:"ledger_status"`
	Acceptance   string   `json:"acceptance"`
	Decisions    []string `json:"waiting_decision_ids"`
}

type MapOverview struct {
	Project MapProject    `json:"project"`
	Needs   []NeedSummary `json:"needs"`
}

// EpicSummary is the all-status directory row. It deliberately doesn't
// require reading decisions, child nodes, runtime state, or artifacts.
type EpicSummary struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Need   string `json:"requirement,omitempty"`
	Status string `json:"status"`
}

type MapNeed struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	NeedLine     string `json:"need_line"`
	DataLine     string `json:"data_line"`
	Frozen       bool   `json:"frozen"`
	LedgerStatus string `json:"ledger_status"`
}

type MapNode struct {
	ID           string  `json:"id"`
	ParentID     *string `json:"parent_id"`
	Title        string  `json:"title"`
	Role         string  `json:"role"`
	Persona      string  `json:"persona,omitempty"`
	Repository   string  `json:"repository,omitempty"`
	Step         string  `json:"step,omitempty"`
	Playbook     string  `json:"playbook,omitempty"`
	Size         string  `json:"size,omitempty"`
	LedgerStatus string  `json:"ledger_status"`
	Disposition  string  `json:"disposition"`
	Acceptance   string  `json:"acceptance"`
	Integration  string  `json:"integration"`
	FailCount    int     `json:"fail_count"`
	FrameStale   bool    `json:"frame_stale,omitempty"`
}

type MapRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type MapRelation struct {
	Type string `json:"type"`
	From MapRef `json:"from"`
	To   MapRef `json:"to"`
	Gate string `json:"gate,omitempty"`
}

type MapDecision struct {
	ID         string `json:"id"`
	FromNodeID string `json:"from_node_id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Status     string `json:"ledger_status"`
}

type MapDecisionDetail struct {
	MapDecision
	Field    string `json:"field,omitempty"`
	Previous string `json:"previous,omitempty"`
	Proposed string `json:"proposed,omitempty"`
}

type NeedGraph struct {
	Need              MapNeed       `json:"need"`
	Nodes             []MapNode     `json:"nodes"`
	Relations         []MapRelation `json:"relations"`
	Decisions         []MapDecision `json:"decisions"`
	StructureComplete bool          `json:"structure_complete"`
	RelationsComplete bool          `json:"relations_complete"`
}

type MapRuntime struct {
	State     string     `json:"state"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	Tool      string     `json:"tool,omitempty"`
	Persona   string     `json:"persona,omitempty"`
}

type EvidenceRef struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Archive   bool   `json:"archived"`
	AttemptID string `json:"attempt_id,omitempty"`
}

type MapReport struct {
	Availability        string           `json:"availability"`
	LastRecordedVerdict string           `json:"last_recorded_verdict,omitempty"`
	AttemptID           string           `json:"attempt_id,omitempty"`
	AttemptNumber       int              `json:"attempt_number,omitempty"`
	SubmissionState     string           `json:"submission_state,omitempty"`
	SubmittedAt         string           `json:"submitted_at,omitempty"`
	Verification        *MapVerification `json:"verification,omitempty"`
}

// MapVerification exposes only known status, timestamps and Git object IDs.
type MapVerification struct {
	State  string `json:"state"`
	Commit string `json:"commit,omitempty"`
	At     string `json:"at,omitempty"`
}

func publicReceiptTime(s string) string {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

type NodeDetail struct {
	NeedID           string        `json:"need_id"`
	Node             MapNode       `json:"node"`
	Description      string        `json:"description"`
	ExpectedProof    string        `json:"expected_proof,omitempty"`
	TakenBy          string        `json:"taken_by,omitempty"`
	Relations        []MapRelation `json:"relations"`
	Report           MapReport     `json:"report"`
	Runtime          MapRuntime    `json:"runtime"`
	Evidence         []EvidenceRef `json:"evidence"`
	EvidenceComplete bool          `json:"evidence_complete"`
}

type EvidenceReport struct {
	Verdict   string `json:"verdict,omitempty"`
	ProofKind string `json:"proof_kind,omitempty"`
	Meaning   string `json:"meaning,omitempty"`
}

type MapExcerpt struct {
	State     string `json:"state"`
	Text      string `json:"text,omitempty"`
	Truncated bool   `json:"truncated"`
}

type MapEvidence struct {
	EvidenceRef
	NodeID  string          `json:"node_id"`
	Binding string          `json:"binding"`
	Report  *EvidenceReport `json:"report,omitempty"`
	Excerpt MapExcerpt      `json:"excerpt"`
}

// Observer owns query state only. It cannot dispatch work, resolve a decision,
// or run a proof. All public DTOs use only fields from this read model.
type Observer struct {
	project   MapProject
	ledger    mapLedger
	files     mapFiles
	runtime   mapRuntimeSource // nil unless the operator allows hc queries
	excerpts  bool
	overviews observationCache[MapOverview]
	catalog   observationCache[[]EpicSummary]
	graphs    observationCache[NeedGraph]
}

type mapLedger interface {
	needs(context.Context) ([]issue, error)
	children(context.Context, string) ([]issue, error)
	decisions(context.Context, string) ([]issue, error)
	rows(context.Context, []string) (map[string]issue, error)
	dependencies(context.Context, []string) (map[string][]issueDependency, error)
}

type mapFiles interface {
	index(string, EvidenceRef) ([]EvidenceRef, string, bool)
	read(string, EvidenceRef) (string, bool, error)
	mapping(string) (runtimeMapping, error)
}

type mapRuntimeSource interface {
	live(context.Context, string) ([]terminal, error)
}

func mapID(s string) bool {
	if len(s) == 0 || len(s) > 160 || !safeID(s) {
		return false
	}
	for i, c := range s {
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alnum && (i == 0 || c != '.' && c != '-' && c != '_') {
			return false
		}
	}
	return true
}

func observe[T any](data T) Observation[T] {
	now := time.Now().UTC()
	return Observation[T]{data, ObservationMeta{now, map[string]ObservationSource{
		"beads": {State: "fresh", LastSuccessAt: &now},
	}}}
}

func (m *ObservationMeta) source(name string, available bool) {
	if available {
		now := time.Now().UTC()
		m.Sources[name] = ObservationSource{"fresh", &now}
	} else {
		m.Sources[name] = ObservationSource{State: "unavailable"}
	}
}

func (o *Observer) Overview(ctx context.Context) (Observation[MapOverview], error) {
	return o.overviews.get(ctx, "project", func(ctx context.Context) (Observation[MapOverview], error) {
		issues, err := o.ledger.needs(ctx)
		if err != nil {
			return Observation[MapOverview]{}, ErrMapUnavailable
		}
		decisions, dErr := o.ledger.decisions(ctx, "")
		waiting := map[string][]string{}
		for _, d := range decisions {
			if d.Status == "closed" || !d.has("hv:decision") || !mapID(d.ID) {
				continue
			}
			for _, label := range d.Labels {
				if id, ok := strings.CutPrefix(label, "need:"); ok {
					waiting[id] = append(waiting[id], d.ID)
				}
			}
		}
		data := MapOverview{Project: o.project, Needs: []NeedSummary{}}
		for _, i := range issues {
			if i.Status == "closed" || !i.has("hv:need") || !mapID(i.ID) {
				continue
			}
			ids := waiting[i.ID]
			slices.Sort(ids)
			if dErr == nil && ids == nil {
				ids = []string{}
			}
			data.Needs = append(data.Needs, NeedSummary{i.ID, i.Title, i.get("frame_need"), i.Status, mapAcceptance(i, true), ids})
		}
		slices.SortFunc(data.Needs, func(a, b NeedSummary) int { return strings.Compare(a.ID, b.ID) })
		out := observe(data)
		out.Meta.source("beads_decisions", dErr == nil)
		return out, nil
	})
}

func (o *Observer) Epics(ctx context.Context) (Observation[[]EpicSummary], error) {
	return o.catalog.get(ctx, "project", func(ctx context.Context) (Observation[[]EpicSummary], error) {
		issues, err := o.ledger.needs(ctx)
		if err != nil {
			return Observation[[]EpicSummary]{}, ErrMapUnavailable
		}
		rows := []EpicSummary{}
		for _, i := range issues {
			if i.has("hv:need") && i.has("hv:node") && mapID(i.ID) {
				rows = append(rows, EpicSummary{i.ID, i.Title, i.get("frame_need"), i.Status})
			}
		}
		slices.SortFunc(rows, func(a, b EpicSummary) int {
			if n := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); n != 0 {
				return n
			}
			return strings.Compare(a.ID, b.ID)
		})
		return observe(rows), nil
	})
}

func (o *Observer) Need(ctx context.Context, id string) (Observation[NeedGraph], error) {
	if !mapID(id) {
		return Observation[NeedGraph]{}, ErrMapInvalid
	}
	return o.graphs.get(ctx, id, func(ctx context.Context) (Observation[NeedGraph], error) {
		return o.readNeed(ctx, id)
	})
}

func (o *Observer) localNeed(ctx context.Context, id string) (issue, error) {
	if !mapID(id) {
		return issue{}, ErrMapInvalid
	}
	rows, err := o.ledger.rows(ctx, []string{id})
	if err != nil {
		return issue{}, ErrMapUnavailable
	}
	return mapNeedRow(rows, id)
}

func mapNeedRow(rows map[string]issue, id string) (issue, error) {
	i := rows[id]
	if i.ID != id || !i.has("hv:need") || !i.has("hv:node") {
		return issue{}, ErrMapNotFound
	}
	return i, nil
}

// The engine only permits owners to create children. Query their configured
// direct children first, then batch outgoing dependency reads.
func (o *Observer) readNeed(ctx context.Context, id string) (Observation[NeedGraph], error) {
	r, err := o.localNeed(ctx, id)
	if err != nil {
		return Observation[NeedGraph]{}, err
	}
	const maxNodes = 400
	ordered := []issue{r}
	parents := map[string]string{r.ID: ""}
	structureComplete := true
	for j := 0; j < len(ordered); j++ {
		i := ordered[j]
		if i.ID != id && i.role() != "owner" {
			continue
		}
		children, err := o.ledger.children(ctx, i.ID)
		if err != nil {
			structureComplete = false
			if ctx.Err() != nil {
				break
			}
			continue
		}
		slices.SortFunc(children, func(a, b issue) int {
			if cmp := slices.Compare(nodeOrder(a.ID), nodeOrder(b.ID)); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.ID, b.ID)
		})
		for _, c := range children {
			if !c.has("hv:node") || c.has("hv:need") {
				continue
			}
			if _, duplicate := parents[c.ID]; duplicate || len(ordered) >= maxNodes || !mapID(c.ID) || (c.ParentID != "" && c.ParentID != i.ID) {
				structureComplete = false
				continue
			}
			parents[c.ID] = i.ID
			ordered = append(ordered, c)
		}
	}
	depErr := o.fillDependencies(ctx, ordered)
	decisions, decisionErr := o.ledger.decisions(ctx, id)
	g := NeedGraph{
		Need:  MapNeed{r.ID, r.Title, r.get("frame_need"), r.get("frame_data"), str(r.Meta["hv_frozen"]) == "true", r.Status},
		Nodes: []MapNode{}, Relations: []MapRelation{}, Decisions: []MapDecision{},
		StructureComplete: structureComplete, RelationsComplete: structureComplete && depErr == nil && decisionErr == nil,
	}
	refs := make(map[string]issue, len(ordered)+len(decisions))
	for _, row := range ordered {
		refs[row.ID] = row
	}
	slices.SortFunc(decisions, func(a, b issue) int { return strings.Compare(a.ID, b.ID) })
	for _, d := range decisions {
		if !d.has("hv:decision") || !mapID(d.ID) || !d.has("need:"+id) {
			continue
		}
		from := d.get("from")
		if _, belongs := parents[from]; !belongs {
			g.RelationsComplete = false
			continue
		}
		refs[d.ID] = d
		g.Decisions = append(g.Decisions, decisionSummary(d))
		g.Relations = append(g.Relations, MapRelation{"raised_by", MapRef{"decision", d.ID}, MapRef{"node", from}, ""})
	}
	o.fillExternalStatus(ctx, ordered, refs)
	for _, i := range ordered {
		g.Nodes = append(g.Nodes, projectNode(i, parents[i.ID], isBurned(i.ID, parents, refs), frameRevision(r)))
		g.Relations = append(g.Relations, nodeRelations(i, refs)...)
	}
	out := observe(g)
	out.Meta.source("beads_structure", g.StructureComplete)
	out.Meta.source("beads_relations", g.RelationsComplete)
	return out, nil
}

func mapAcceptance(i issue, isRoot bool) string {
	if a, ok := currentAttempt(i); ok {
		if r, ok := currentAcceptance(i, a); ok {
			if r.State == "rejected" {
				return "rejected"
			}
			if (isRoot && i.has("hv:accepted")) || (!isRoot && i.Status == "closed") {
				switch r.State {
				case "accepted", "hypothesis_deferred":
					return r.State
				}
			}
		}
		if i.Status == "closed" {
			return "unknown"
		}
		return "pending"
	}
	if hasTrackedAttempt(i) {
		return "unknown"
	}
	if isRoot {
		if i.has("hv:accepted") {
			return "accepted"
		}
	} else if i.Status == "closed" {
		switch {
		case i.closedWith("VERIFIED"):
			return "accepted"
		case i.closedWith("hypothesis"):
			return "hypothesis_deferred"
		}
	}
	if i.Status == "closed" || i.Status == "" {
		return "unknown"
	}
	return "pending"
}

func isBurned(id string, parents map[string]string, rows map[string]issue) bool {
	for ; id != ""; id = parents[id] {
		i := rows[id]
		if i.has("hv:burned") || i.closedWith("burned") {
			return true
		}
	}
	return false
}

func projectNode(i issue, p string, burned bool, frame int) MapNode {
	n := MapNode{
		ID: i.ID, Title: i.Title, Role: i.role(), Persona: i.get("persona"), Step: i.get("step"),
		Playbook: i.get("playbook"), Size: i.get("size"), LedgerStatus: i.Status, Repository: i.get("repo"),
		Disposition: "normal", Acceptance: mapAcceptance(i, p == ""), Integration: "not_recorded",
		FailCount: intValue(i.Meta["hv_fail_count"]),
	}
	if a, ok := currentAttempt(i); ok {
		n.FrameStale = a.Frame != frame
	}
	if p != "" {
		n.ParentID = &p
	}
	if burned {
		n.Disposition = "burned"
	} else if i.has("hv:exhausted") {
		n.Disposition = "exhausted"
	} else if i.Status == "" {
		n.Disposition = "unknown"
	}
	if str(i.Meta["hv_merged"]) == "true" {
		n.Integration = "merged_to_parent"
		if i.get("lane") == "yes" && i.get("delivered_commit") != "" {
			n.Integration = "delivered_to_epic"
		}
	} else if p == "" || i.get("taken_by") != "" || i.role() == "planner" || i.role() == "checker" {
		n.Integration = "not_applicable"
	} else if i.role() == "" {
		n.Integration = "unknown"
	}
	return n
}

// Newer Beads lists carry raw edges, but older or proxied sources may emit
// counts only. Never treat absence of a dependency field as an empty graph.
func (o *Observer) fillDependencies(ctx context.Context, rows []issue) error {
	missing := []string{}
	for i := range rows {
		n := &rows[i]
		n.Dependencies = slices.Clone(n.Dependencies)
		count := 0
		for j := range n.Dependencies {
			d := &n.Dependencies[j]
			if d.DependsOnID != "" {
				d.ID, d.Type = d.DependsOnID, d.RawType
			}
			if d.Type != "parent-child" && d.Type != "" {
				count++
			}
		}
		if n.DependencyCount != nil && *n.DependencyCount > count || n.DependencyCount == nil && n.Dependencies == nil {
			missing = append(missing, n.ID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	more, err := o.ledger.dependencies(ctx, missing)
	for i := range rows {
		if deps, ok := more[rows[i].ID]; ok {
			rows[i].Dependencies = deps
		}
	}
	return err
}

func (o *Observer) fillExternalStatus(ctx context.Context, rows []issue, known map[string]issue) {
	ids := []string{}
	seen := map[string]bool{}
	for _, n := range rows {
		for _, d := range n.Dependencies {
			if d.Type == "blocks" && d.Status == "" && known[d.ID].Status == "" && mapID(d.ID) && !seen[d.ID] {
				seen[d.ID] = true
				ids = append(ids, d.ID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	found, _ := o.ledger.rows(ctx, ids)
	for _, n := range rows {
		for j, d := range n.Dependencies {
			if d.Status == "" {
				n.Dependencies[j].Status = found[d.ID].Status
			}
		}
	}
}

func nodeRelations(i issue, known map[string]issue) []MapRelation {
	out := []MapRelation{}
	from := MapRef{"node", i.ID}
	for _, d := range i.Dependencies {
		if d.Type != "blocks" || !mapReferenceID(d.ID) {
			continue
		}
		gate := "unknown"
		status := d.Status
		if row, ok := known[d.ID]; status == "" && ok {
			status = row.Status
		}
		if status == "closed" {
			gate = "clear"
		} else if status != "" {
			gate = "waiting"
		}
		out = append(out, MapRelation{"requires", from, mapRef(d.ID, known), gate})
	}
	if to := i.get("target_bead"); mapReferenceID(to) {
		out = append(out, MapRelation{"reviews", from, mapRef(to, known), ""})
	}
	slices.SortFunc(out, func(a, b MapRelation) int {
		if cmp := strings.Compare(a.Type, b.Type); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.To.ID, b.To.ID)
	})
	return out
}

func mapReferenceID(id string) bool {
	if mapID(id) {
		return true
	}
	// Beads cross-database capability references are display-only, never
	// passed as a route, filename or executable argument by the observer.
	parts := strings.Split(id, ":")
	return len(parts) == 3 && parts[0] == "external" && mapID(parts[1]) && mapID(parts[2])
}

func mapRef(id string, known map[string]issue) MapRef {
	if known == nil {
		return MapRef{"reference", id}
	}
	if i, ok := known[id]; ok {
		if i.has("hv:decision") {
			return MapRef{"decision", id}
		}
		return MapRef{"node", id}
	}
	return MapRef{"external", id}
}

func decisionSummary(i issue) MapDecision {
	return MapDecision{i.ID, i.get("from"), i.get("kind"), i.Title, i.Status}
}

// Resolve authorization against live Beads reads before looking at node files.
// An older Beads without a parent field may suggest a candidate via its ID;
// membership is still verified by querying that parent's actual children.
func (o *Observer) resolveNode(ctx context.Context, needID, nodeID string) (issue, string, bool, int, error) {
	if !mapID(needID) || !mapID(nodeID) {
		return issue{}, "", false, 0, ErrMapInvalid
	}
	rows, err := o.ledger.rows(ctx, unique([]string{needID}, nodeID))
	if err != nil {
		return issue{}, "", false, 0, ErrMapUnavailable
	}
	need, err := mapNeedRow(rows, needID)
	if err != nil {
		return issue{}, "", false, 0, err
	}
	n, ok := rows[nodeID]
	if !ok || !n.has("hv:node") || n.has("hv:need") && nodeID != needID {
		return issue{}, "", false, 0, ErrMapNotFound
	}
	firstParent := ""
	burned := false
	visited := map[string]bool{}
	for i := n; ; {
		if visited[i.ID] || len(visited) > 32 {
			return issue{}, "", false, 0, ErrMapUnavailable
		}
		visited[i.ID] = true
		burned = burned || i.has("hv:burned") || i.closedWith("burned")
		if i.ID == needID {
			return n, firstParent, burned, frameRevision(i), nil
		}
		p := i.ParentID
		if p == "" {
			p = parent(i.ID)
			if !mapID(p) {
				return issue{}, "", false, 0, ErrMapNotFound
			}
			children, err := o.ledger.children(ctx, p)
			if err != nil {
				return issue{}, "", false, 0, ErrMapUnavailable
			}
			if !slices.ContainsFunc(children, func(c issue) bool { return c.ID == i.ID }) {
				return issue{}, "", false, 0, ErrMapNotFound
			}
		}
		if !mapID(p) {
			return issue{}, "", false, 0, ErrMapUnavailable
		}
		if i.ID == nodeID {
			firstParent = p
		}
		if p == needID {
			i = need
			continue
		}
		rows, err := o.ledger.rows(ctx, []string{p})
		if err != nil {
			return issue{}, "", false, 0, err
		}
		i, ok = rows[p]
		if !ok || !i.has("hv:node") || i.has("hv:need") && i.ID != needID {
			return issue{}, "", false, 0, ErrMapNotFound
		}
	}
}

func (o *Observer) Node(ctx context.Context, needID, nodeID string) (Observation[NodeDetail], error) {
	ctx, cancel := context.WithTimeout(ctx, observationBudget)
	defer cancel()
	i, p, burned, frame, err := o.resolveNode(ctx, needID, nodeID)
	if err != nil {
		return Observation[NodeDetail]{}, err
	}
	nodeRows := []issue{i}
	depErr := o.fillDependencies(ctx, nodeRows)
	o.fillExternalStatus(ctx, nodeRows, nil)
	i = nodeRows[0]
	report := MapReport{Availability: "unknown", LastRecordedVerdict: publicVerdict(i.get("verdict"))}
	ref, _ := materialRef("current-report")
	var refs []EvidenceRef
	complete, checkedMaterials := true, false
	if a, tracked := currentAttempt(i); tracked {
		report.AttemptID, report.AttemptNumber = a.ID, a.Number
		report.SubmissionState, report.Availability = "pending", "absent"
		report.LastRecordedVerdict = ""
		ref = EvidenceRef{}
		if s, ok := currentSubmission(i, a); ok {
			report.SubmissionState, report.SubmittedAt, report.LastRecordedVerdict = "submitted", publicReceiptTime(s.At), publicVerdict(s.Verdict)
			if s.Material {
				report.Availability = "disabled"
				ref = EvidenceRef{Key: "current-report", Kind: "report", AttemptID: a.ID}
			}
			// Even without a body, the receipt itself can be inspected.
			refs = append(refs, EvidenceRef{Key: "current-report", Kind: "report", AttemptID: a.ID})
		}
		if r, ok := currentAcceptance(i, a); ok {
			switch r.State {
			case "accepted", "hypothesis_deferred", "rejected":
				report.Verification = &MapVerification{State: r.State, At: publicReceiptTime(r.At)}
				if gitObjectPattern.MatchString(r.Commit) {
					report.Verification.Commit = r.Commit
				}
			}
			refs = append(refs, EvidenceRef{Key: "proof-log", Kind: "verification"})
		}
		if o.excerpts {
			var indexed []EvidenceRef
			indexed, report.Availability, complete = o.files.index(nodeID, ref)
			checkedMaterials = true
			for _, f := range indexed {
				if !slices.ContainsFunc(refs, func(r EvidenceRef) bool { return r.Key == f.Key }) {
					refs = append(refs, f)
				}
			}
		}
	} else if !hasTrackedAttempt(i) && o.excerpts {
		refs, report.Availability, complete = o.files.index(nodeID, ref) // legacy materials
		checkedMaterials = true
	}
	if refs == nil {
		refs = []EvidenceRef{}
	}
	out := observe(NodeDetail{
		NeedID: needID, Node: projectNode(i, p, burned, frame), Description: i.Description,
		ExpectedProof: publicProofKinds(fallback(i.get("proof"), "ran")), TakenBy: i.get("taken_by"),
		Relations: nodeRelations(i, nil), Report: report,
		Evidence: refs, EvidenceComplete: complete,
	})
	out.Meta.source("beads_relations", depErr == nil)
	if checkedMaterials {
		out.Meta.source("materials", complete)
	}
	out.Data.Runtime = o.runtimeState(ctx, i, &out.Meta)
	out.Meta.ObservedAt = time.Now().UTC()
	return out, nil
}

func (o *Observer) Decision(ctx context.Context, needID, id string) (Observation[MapDecisionDetail], error) {
	ctx, cancel := context.WithTimeout(ctx, observationBudget)
	defer cancel()
	if !mapID(needID) || !mapID(id) {
		return Observation[MapDecisionDetail]{}, ErrMapInvalid
	}
	rows, err := o.ledger.rows(ctx, []string{id})
	if err != nil {
		return Observation[MapDecisionDetail]{}, err
	}
	i, ok := rows[id]
	if !ok || !i.has("hv:decision") || !i.has("need:"+needID) || !mapID(i.get("from")) {
		return Observation[MapDecisionDetail]{}, ErrMapNotFound
	}
	if _, _, _, _, err := o.resolveNode(ctx, needID, i.get("from")); err != nil {
		return Observation[MapDecisionDetail]{}, err
	}
	data := MapDecisionDetail{MapDecision: decisionSummary(i)}
	if data.Kind == "meaning" && slices.Contains([]string{"need", "data"}, i.get("field")) {
		data.Field, data.Previous, data.Proposed = i.get("field"), i.get("previous"), i.get("proposed")
	}
	return observe(data), nil
}

func publicVerdict(s string) string {
	if slices.Contains(Verdicts, s) {
		return s
	}
	return ""
}

func publicProofKinds(s string) string {
	if slices.Contains(ProofTypes, s) {
		return s
	}
	return ""
}

func unavailable(err error) error {
	if errors.Is(err, ErrMapNotFound) || errors.Is(err, ErrMapInvalid) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrMapUnavailable, err)
}
