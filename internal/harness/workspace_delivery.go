package harness

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type workspaceInput struct {
	Node   string `json:"node,omitempty"`
	Commit string `json:"commit"`
	Common string `json:"common"`
}

type releaseResult struct {
	Commit string `json:"commit"`
	State  string `json:"state"`
	At     string `json:"at"`
}

func (e *Engine) workspaceEpic(id string) (issue, error) {
	if e.workspace == nil || parent(id) != "" || !safeID(id) {
		return issue{}, errors.New("This command requires a workspace Epic")
	}
	i, err := e.ledger.show(id)
	if err != nil {
		return issue{}, err
	}
	if !i.has("hv:need") {
		return issue{}, fmt.Errorf("%s is not an Epic", id)
	}
	return i, nil
}

// Input pins a read-only repository dependency without opening a write lane.
func (e *Engine) Input(id, name, ref string) error {
	return e.lock(func() error {
		if e.actor != "" && e.actor != id {
			return errors.New("Only the Epic owner or the human can pin proof inputs")
		}
		need, err := e.workspaceEpic(id)
		if err != nil {
			return err
		}
		if need.Status == "closed" {
			return errors.New("Cannot change inputs for a closed Epic")
		}
		r, ok := e.workspace.Repos[name]
		if !ok {
			return fmt.Errorf("Unknown workspace repository %q", name)
		}
		_, commit, err := resolveBase(r.Path, fallback(ref, "HEAD"))
		if err != nil {
			return err
		}
		pins, _ := metaRecord[map[string]workspaceInput](need, "hv_workspace_pins")
		if pins == nil {
			pins = map[string]workspaceInput{}
		}
		pins[name] = workspaceInput{Commit: commit, Common: r.common}
		if err := e.ledger.update(id, change{meta: Data{"hv_workspace_pins": pins}, note: "PIN PROOF INPUT " + name + " " + commit}); err != nil {
			return err
		}
		return e.say(Data{"repo": name, "commit": commit})
	})
}

func (e *Engine) checkWorkspaceChildren(owner issue, children []issue, frame int, head string) error {
	for _, child := range children {
		if child.has("hv:burned") {
			continue
		}
		if child.Status != "closed" {
			return &Outcome{Waiting, child.ID + " must be accepted or discarded before delivering " + owner.ID}
		}
		a, _ := currentAttempt(child)
		r, ok := currentAcceptance(child, a)
		if !ok || a.Frame != frame || r.State != "accepted" && r.State != "hypothesis_deferred" {
			return &Outcome{Waiting, child.ID + " has no accepted evidence for the current frame"}
		}
		if child.role() != "owner" && child.role() != "worker" {
			continue
		}
		if child.get("taken_by") != owner.ID && child.Meta["hv_merged"] != true {
			return &Outcome{Waiting, "Run hv merge " + child.ID + " before delivering " + owner.ID}
		}
		if head != "" {
			contains, err := gitAncestor(owner.get("workdir"), r.Commit, head)
			if err != nil {
				return err
			}
			if !contains {
				return &Outcome{Waiting, child.ID + " is no longer included in the owning branch"}
			}
		}
	}
	return nil
}

func (e *Engine) workspaceInputs(need issue, children []issue) (map[string]workspaceInput, error) {
	if err := e.checkWorkspaceChildren(need, children, frameRevision(need), ""); err != nil {
		return nil, err
	}
	inputs, _ := metaRecord[map[string]workspaceInput](need, "hv_workspace_pins")
	if inputs == nil {
		inputs = map[string]workspaceInput{}
	}
	for _, child := range children {
		if child.has("hv:burned") || child.get("lane") != "yes" {
			continue
		}
		r, err := e.repo(child)
		if err != nil {
			return nil, err
		}
		a, _ := currentAttempt(child)
		receipt, _ := currentAcceptance(child, a)
		dir, b := e.nodePaths(child)
		if !samePath(dir, child.get("workdir")) || b != child.get("branch") {
			return nil, fmt.Errorf("%s does not have its expected repository checkout", child.ID)
		}
		if err := e.validateCheckout(r, dir, b); err != nil {
			return nil, err
		}
		head, err := cleanHead(dir)
		if err != nil || !gitObjectPattern.MatchString(receipt.Commit) || head != receipt.Commit || child.get("delivered_commit") != receipt.Commit {
			return nil, &Outcome{Waiting, child.ID + " changed after delivery; reopen and review the new candidate"}
		}
		contains, err := gitAncestor(r.Path, child.get("repo_base_commit"), head)
		if err != nil {
			return nil, err
		}
		if !contains {
			return nil, &Outcome{Waiting, child.ID + " no longer contains its pinned base"}
		}

		name := child.get("repo")
		if inputs[name].Node != "" {
			return nil, fmt.Errorf("Multiple deliveries for repository %s", name)
		}
		inputs[name] = workspaceInput{Node: child.ID, Commit: head, Common: r.common}
	}
	return inputs, nil
}

type proofWorkspace struct {
	dir   string
	paths map[string]string
}

func (e *Engine) proofSnapshots(inputs map[string]workspaceInput, primary string) (proofWorkspace, func(), error) {
	p := proofWorkspace{dir: e.project, paths: map[string]string{}}
	if len(inputs) == 0 {
		return p, func() {}, nil
	}
	area, err := os.MkdirTemp(e.state, "proof-")
	if err != nil {
		return p, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(area) }
	for _, name := range sortedRepoNames(inputs) {
		input := inputs[name]
		r, ok := e.workspace.Repos[name]
		if !ok || !gitObjectPattern.MatchString(input.Commit) || !samePath(input.Common, r.common) {
			cleanup()
			return p, nil, fmt.Errorf("Invalid proof input for repository %s", name)
		}
		dest := filepath.Join(area, name)
		// An independent checkout does not create a worktree or write a ref
		// in the reference repository. Local alternates avoid copying history.
		if _, err := git(area, "clone", "--quiet", "--shared", "--no-checkout", "--", r.Path, dest); err != nil {
			cleanup()
			return p, nil, err
		}
		if _, err := git(dest, "-c", "core.hooksPath="+filepath.Join(area, "no-hooks"), "checkout", "--quiet", "--detach", input.Commit); err != nil {
			cleanup()
			return p, nil, err
		}
		p.paths[name] = dest
	}
	p.dir = p.paths[primary]
	if p.dir == "" {
		p.dir = p.paths[sortedRepoNames(inputs)[0]]
	}
	return p, cleanup, nil
}

func (p proofWorkspace) env() []string {
	var env []string
	for _, name := range sortedRepoNames(p.paths) {
		env = append(env, "HV_WT_"+strings.ToUpper(strings.ReplaceAll(name, "-", "_"))+"="+p.paths[name])
	}
	return env
}

func (p proofWorkspace) recheck(inputs map[string]workspaceInput) error {
	for name, dir := range p.paths {
		if head, err := cleanHead(dir); err != nil || head != inputs[name].Commit {
			return &Outcome{Waiting, "Proof changed the snapshot for " + name + "; no acceptance was recorded"}
		}
	}
	return nil
}

func (e *Engine) ReleasePlan(id string, order, requires []string) error {
	if e.actor != "" {
		return errors.New("Only a human can set publication order")
	}
	return e.lock(func() error {
		need, err := e.workspaceEpic(id)
		if err != nil {
			return err
		}
		if len(order) == 0 || len(unique(nil, order...)) != len(order) {
			return errors.New("Supply a nonempty publication order with each repository listed once")
		}
		for _, name := range order {
			if _, ok := e.workspace.Repos[name]; !ok {
				return fmt.Errorf("Unknown workspace repository %q", name)
			}
		}
		if err := e.checkReleaseDependencies(id, requires); err != nil {
			return err
		}

		if results, _ := metaRecord[map[string]releaseResult](need, "hv_release_results"); len(results) > 0 {
			old, _ := metaRecord[[]string](need, "hv_release_order")
			oldRequires, _ := metaRecord[[]string](need, "hv_release_requires")
			if !slices.Equal(old, order) || !slices.Equal(oldRequires, requires) {
				return errors.New("Cannot change publication order or prerequisites after recording a result")
			}
		}
		if err := e.ledger.update(id, change{meta: Data{"hv_release_order": order, "hv_release_requires": requires}, note: "PUBLICATION ORDER " + strings.Join(order, " -> ") + "; REQUIRES " + strings.Join(requires, ", ")}); err != nil {
			return err
		}
		return e.say(Data{"epic": id, "order": order, "requires": requires})
	})
}

func (e *Engine) ReleaseMark(id, name, commit, state, note string) error {
	if e.actor != "" || !slices.Contains([]string{"published", "failed"}, state) || !gitObjectPattern.MatchString(commit) || strings.TrimSpace(note) == "" {
		return errors.New("A human must specify --repo, the accepted --commit, --state published|failed, and --note with deployment evidence")
	}
	return e.lock(func() error {
		need, err := e.workspaceEpic(id)
		if err != nil {
			return err
		}
		inputs, err := e.currentReleaseInputs(need)
		if err != nil {
			return err
		}
		requires, _ := metaRecord[[]string](need, "hv_release_requires")
		for _, requirement := range requires {
			upstream, err := e.workspaceEpic(requirement)
			if err != nil {
				return err
			}
			if !e.fullyPublished(upstream) {
				return &Outcome{Waiting, "Publish required Epic " + requirement + " before " + id}
			}
		}

		if inputs[name].Node == "" || inputs[name].Commit != commit {
			return fmt.Errorf("%s %s is not an accepted repository delivery for this Epic", name, commit)
		}
		order, _ := metaRecord[[]string](need, "hv_release_order")
		wanted := 0
		for n, input := range inputs {
			if input.Node != "" {
				wanted++
				if !slices.Contains(order, n) {
					return fmt.Errorf("Publication order is missing repository %s", n)
				}
			}
		}
		if len(order) != wanted {
			return errors.New("Publication order must list exactly the repositories being delivered")
		}
		results, _ := metaRecord[map[string]releaseResult](need, "hv_release_results")
		if results == nil {
			results = map[string]releaseResult{}
		}
		for _, n := range order {
			if n == name {
				break
			}
			if results[n].State != "published" || results[n].Commit != inputs[n].Commit {
				return &Outcome{Waiting, "Record publication of " + n + " before " + name}
			}
		}
		if results[name].State == "published" && results[name].Commit == commit && state == "failed" {
			return errors.New("Cannot replace a successful publication of this commit with a failed attempt")
		}
		results[name] = releaseResult{Commit: commit, State: state, At: receiptTime()}
		if err := e.ledger.update(id, change{meta: Data{"hv_release_results": results}, note: "PUBLICATION " + name + " " + state + " " + commit + ": " + note}); err != nil {
			return err
		}
		return e.say(Data{"epic": id, "repo": name, "state": state, "commit": commit, "publication": publicationState(order, results, inputs)})
	})
}

func (e *Engine) checkReleaseDependencies(id string, requires []string) error {
	visiting := map[string]bool{id: true}
	done := map[string]bool{}
	var visit func(string) error
	visit = func(key string) error {
		if visiting[key] {
			return fmt.Errorf("Publication dependencies form a cycle at %s", key)
		}
		if done[key] {
			return nil
		}
		other, err := e.workspaceEpic(key)
		if err != nil {
			return err
		}
		visiting[key] = true
		deps, _ := metaRecord[[]string](other, "hv_release_requires")
		for _, dep := range deps {
			if err := visit(dep); err != nil {
				return err
			}
		}
		delete(visiting, key)
		done[key] = true
		return nil
	}
	for _, requirement := range requires {
		if err := visit(requirement); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) currentReleaseInputs(need issue) (map[string]workspaceInput, error) {
	children, err := e.children(need.ID)
	if err != nil {
		return nil, err
	}
	inputs, err := e.workspaceInputs(need, children)
	if err != nil {
		return nil, err
	}
	a, _ := currentAttempt(need)
	r, ok := currentAcceptance(need, a)
	if !ok || r.State != "accepted" || a.Frame != frameRevision(need) || !maps.Equal(inputs, r.Inputs) {
		return nil, &Outcome{Waiting, "The current combination has not passed Epic acceptance"}
	}
	return inputs, nil
}

func (e *Engine) fullyPublished(need issue) bool {
	inputs, err := e.currentReleaseInputs(need)
	if err != nil {
		return false
	}
	order, _ := metaRecord[[]string](need, "hv_release_order")
	results, _ := metaRecord[map[string]releaseResult](need, "hv_release_results")
	for name, input := range inputs {
		if input.Node != "" && !slices.Contains(order, name) {
			return false
		}
	}
	return publicationState(order, results, inputs) == "published"
}

func (e *Engine) ReleaseStatus(id string) error {
	need, err := e.workspaceEpic(id)
	if err != nil {
		return err
	}
	order, _ := metaRecord[[]string](need, "hv_release_order")
	results, _ := metaRecord[map[string]releaseResult](need, "hv_release_results")
	requires, _ := metaRecord[[]string](need, "hv_release_requires")
	inputs, err := e.currentReleaseInputs(need)
	var waiting string
	if err != nil {
		var out *Outcome
		if !errors.As(err, &out) || out.Code != Waiting {
			return err
		}
		waiting = out.Message
	}
	return e.say(Data{"epic": id, "order": order, "requires": requires, "results": results,
		"publication": publicationState(order, results, inputs), "proof_current": waiting == "", "waiting": waiting})
}

func publicationState(order []string, results map[string]releaseResult, inputs map[string]workspaceInput) string {
	published, failed := 0, false
	for _, name := range order {
		r := results[name]
		if r.Commit == "" || inputs != nil && inputs[name].Commit != r.Commit {
			continue
		}
		if r.State == "published" {
			published++
		}
		failed = failed || r.State == "failed"
	}
	switch {
	case published > 0 && published == len(order):
		return "published"
	case published > 0:
		return "partial"
	case failed:
		return "failed"
	default:
		return "pending"
	}
}
