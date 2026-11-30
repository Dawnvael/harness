package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const workspaceFile = ".harness/workspace.toml"

// The private Git directory gives bd a project boundary without initializing
// Git, hooks or a Beads database in the workspace root or in a business repo.
func workspaceLedger(project string) string { return filepath.Join(project, ".harness", "ledger") }

var repoName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
var workspaceID = regexp.MustCompile(`^[a-f0-9]{16}$`)

type workspace struct {
	Primary        string                `toml:"primary_repo"`
	Launcher       []string              `toml:"sandbox_launcher"`
	RequireSandbox bool                  `toml:"require_sandbox"`
	Repos          map[string]repository `toml:"repos"`
}

type repository struct {
	Path      string   `toml:"path"`
	Access    string   `toml:"access"`
	Protected []string `toml:"protected_branches"`
	common    string
}

func canonical(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func inside(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func commonDir(dir string) (string, error) {
	p, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return canonical(p)
}

func readWorkspace(project string) (*workspace, error) {
	f := filepath.Join(project, filepath.FromSlash(workspaceFile))
	b, err := os.ReadFile(f)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var w workspace
	if err := toml.NewDecoder(strings.NewReader(string(b))).DisallowUnknownFields().Decode(&w); err != nil {
		return nil, fmt.Errorf("Read %s: %w", workspaceFile, err)
	}
	if w.RequireSandbox && (len(w.Launcher) == 0 || strings.TrimSpace(w.Launcher[0]) == "") {
		return nil, errors.New("require_sandbox is enabled; configure a workspace sandbox_launcher")
	}
	if len(w.Repos) == 0 {
		return nil, errors.New("workspace must register at least one repository")
	}
	if w.Primary != "" {
		if _, ok := w.Repos[w.Primary]; !ok {
			return nil, fmt.Errorf("Unknown primary_repo %q", w.Primary)
		}
	}
	var commons []string
	for name, r := range w.Repos {
		if !repoName.MatchString(name) || r.Path == "" || filepath.IsAbs(r.Path) || filepath.VolumeName(r.Path) != "" {
			return nil, fmt.Errorf("Invalid repository name or workspace-relative path: %q", name)
		}
		r.Access = fallback(r.Access, "reference")
		if r.Access != "write" && r.Access != "reference" {
			return nil, fmt.Errorf("Repository %s access must be write or reference", name)
		}
		if err := validateProtected(r.Protected); err != nil {
			return nil, fmt.Errorf("Repository %s: %w", name, err)
		}
		r.Path, err = canonical(filepath.Join(project, r.Path))
		if err != nil || !inside(project, r.Path) || inside(filepath.Join(project, ".harness"), r.Path) {
			return nil, fmt.Errorf("Repository %s must resolve to a directory inside the workspace, outside .harness", name)
		}
		top, err := git(r.Path, "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, fmt.Errorf("Repository %s: %w", name, err)
		}
		top, err = canonical(top)
		if err != nil || !samePath(top, r.Path) {
			return nil, fmt.Errorf("Repository %s path is not a Git checkout root", name)
		}
		r.common, err = commonDir(r.Path)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(commons, func(p string) bool { return samePath(p, r.common) }) {
			return nil, fmt.Errorf("Repository %s shares its Git directory with another registered repository", name)
		}
		commons = append(commons, r.common)
		w.Repos[name] = r
	}
	return &w, nil
}

func sortedRepoNames[V any](repos map[string]V) []string {
	names := make([]string, 0, len(repos))
	for name := range repos {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (e *Engine) policyFor(r repository) Policy {
	p := e.policy
	patterns := append(slices.Clone(e.protected), r.Protected...)
	for _, name := range patterns {
		for _, verb := range []string{"checkout", "switch", "merge", "branch -d", "branch -D"} {
			cmd := "git " + verb + " " + name
			p.Proof.Patterns = unique(p.Proof.Patterns, cmd, cmd+" *")
			p.Agent.Tools = unique(p.Agent.Tools, "Bash("+cmd+")", "Bash("+cmd+" *)")
		}
	}
	return p
}

func validateProtected(patterns []string) error {
	for _, pattern := range patterns {
		if pattern == "" || strings.ContainsAny(pattern, " \\:\t\r\n()") {
			return fmt.Errorf("Invalid protected branch pattern %q", pattern)
		}
		if _, err := path.Match(pattern, ""); err != nil {
			return fmt.Errorf("Invalid protected branch pattern %q: %w", pattern, err)
		}
	}
	return nil
}

func (e *Engine) repo(i issue) (repository, error) {
	if e.workspace == nil {
		return repository{Path: e.project, Access: "write"}, nil
	}
	name := i.get("repo")
	if name == "" {
		return repository{}, nil
	}
	r, ok := e.workspace.Repos[name]
	if !ok || !samePath(r.common, i.get("repo_common")) {
		return repository{}, fmt.Errorf("Node %s repository %q is no longer registered at its planned Git directory", i.ID, name)
	}
	return r, nil
}

func (e *Engine) workspaceBranch(id string) string {
	return "hv/" + e.namespace + "/" + slug(id)
}

func (e *Engine) nodePaths(i issue) (dir, b string) {
	if e.workspace == nil {
		return e.worktree(i.ID), branch(i.ID)
	}
	name := i.get("repo")
	id := i.ID
	if i.get("lane") == "yes" {
		id = root(id)
	}
	return filepath.Join(e.state, "checkouts", name, slug(id)), e.workspaceBranch(id)
}

func resolveBase(repo, base string) (string, string, error) {
	ref := base
	if base == "" {
		var err error
		base, err = git(repo, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return "", "", err
		}
		if base == "HEAD" {
			return "", "", errors.New("Repository is detached; specify --base explicitly")
		}
		ref = "refs/heads/" + base
	}
	commit, err := git(repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("Invalid base %q: %w", base, err)
	}
	return base, commit, nil
}

func (e *Engine) bindStep(p issue, s *Step, lanes []issue) error {
	name := s.Meta.Repo
	if e.workspace == nil {
		if name != "" || s.Meta.Base != "" {
			return errors.New("Repository bindings require a workspace configuration")
		}
		return nil
	}
	if p.get("repo") != "" {
		if name != "" && name != p.get("repo") || s.Meta.Base != "" {
			return errors.New("Children inherit their parent's repository and cannot set a different base")
		}
		if _, err := e.repo(p); err != nil {
			return err
		}
		s.binding = Data{"hv_repo": p.get("repo"), "hv_repo_common": p.get("repo_common")}
		return nil
	}
	if name == "" {
		if s.Role == "owner" || s.Role == "worker" || s.Meta.Base != "" {
			return errors.New("Workspace write work must start with a repository owner (use --role owner --repo REPO)")
		}
		return nil
	}
	if s.Role != "owner" || !p.has("hv:need") {
		return errors.New("Only a direct owner child of an Epic can bind a repository")
	}
	r, ok := e.workspace.Repos[name]
	if !ok {
		return fmt.Errorf("Unknown workspace repository %q", name)
	}
	if slices.ContainsFunc(lanes, func(n issue) bool { return n.get("repo") == name && !n.has("hv:burned") && n.get("lane") == "yes" }) {
		return fmt.Errorf("Epic already has an owner for repository %s", name)
	}
	base, commit, err := resolveBase(r.Path, s.Meta.Base)
	if err != nil {
		return err
	}
	s.binding = Data{"hv_repo": name, "hv_repo_common": r.common, "hv_lane": "yes", "hv_base": base, "hv_repo_base_commit": commit}
	return nil
}

// Validate the actual checkout, not just ledger metadata. A managed branch
// must never silently become a human branch or an identically named ref in a
// different repository.
func (e *Engine) validateManagedBranch(r repository, b string) error {
	if e.workspace == nil {
		return nil
	}
	if r.Path == "" || !strings.HasPrefix(b, "hv/"+e.namespace+"/") {
		return errors.New("Refusing to use a branch outside this workspace's managed refs")
	}
	for _, pattern := range append(slices.Clone(e.protected), r.Protected...) {
		if ok, _ := path.Match(pattern, b); ok {
			return fmt.Errorf("Refusing to use protected branch %s", b)
		}
	}
	return nil
}

func (e *Engine) validateCheckout(r repository, dir, b string) error {
	if e.workspace == nil {
		return nil
	}
	if err := e.validateManagedBranch(r, b); err != nil {
		return err
	}

	actual, err := commonDir(dir)
	if err != nil || !samePath(actual, r.common) {
		return fmt.Errorf("%s is not a checkout of the planned repository", dir)
	}
	ref, err := git(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || ref != b {
		return fmt.Errorf("%s is not on its managed branch %s", dir, b)
	}
	return nil
}

func (e *Engine) laneApproved(lane, need issue, r repository) error {
	if r.Access != "reference" {
		return nil
	}
	id := lane.get("repo_decision")
	if !safeID(id) {
		return &Outcome{Waiting, fmt.Sprintf("Repository %s is read-only; request access with hv ask --repo-node %s", lane.get("repo"), lane.ID)}
	}
	d, err := e.ledger.show(id)
	if err != nil {
		return err
	}
	if d.has("hv:decision") && d.get("kind") == "repo-write" && d.Status == "closed" && d.get("repo_target") == lane.ID && d.get("repo") == lane.get("repo") && samePath(d.get("repo_common"), r.common) && d.get("repo_base_commit") == lane.get("repo_base_commit") && intValue(d.Meta["hv_repo_frame"]) == frameRevision(need) && d.CloseReason == "approve" {
		return nil
	}
	return &Outcome{Waiting, fmt.Sprintf("Repository %s has no approved write decision for this lane and frame (%s)", lane.get("repo"), id)}
}

func (e *Engine) checkRepoWrite(i, need issue, r repository) error {
	if e.workspace == nil || r.Access != "reference" {
		return nil
	}
	parts := strings.Split(i.ID, ".")
	if len(parts) < 2 {
		return errors.New("Workspace root is not a repository writer")
	}
	laneID := strings.Join(parts[:2], ".")
	if laneID == i.ID {
		return e.laneApproved(i, need, r)
	}
	lane, err := e.ledger.show(laneID)
	if err != nil {
		return err
	}
	return e.laneApproved(lane, need, r)
}

func (e *Engine) AskRepo(target, question string) error {
	if e.workspace == nil || strings.TrimSpace(question) == "" {
		return errors.New("Repository approval needs a workspace and a nonempty scope")
	}
	return e.lock(func() error {
		if err := actor(e.actor, target, false); err != nil || e.actor == "" {
			return errors.New("Only the Epic owner can ask for write access for its repository child")
		}
		i, err := e.ledger.show(target)
		if err != nil {
			return err
		}
		r, err := e.repo(i)
		if err != nil {
			return err
		}
		if i.get("lane") != "yes" || i.Status == "closed" || r.Access != "reference" {
			return errors.New("Target must be an open repository owner for a reference repository")
		}
		need, err := e.ledger.show(root(target))
		if err != nil {
			return err
		}
		if id := i.get("repo_decision"); id != "" {
			d, err := e.ledger.show(id)
			if err != nil {
				return err
			}
			if d.Status != "closed" || e.laneApproved(i, need, r) == nil {
				return e.say(Data{"asked": id, "blocks": target})
			}
		}
		id, err := e.ledger.create("Allow writes to "+i.get("repo"), "decision", "", question, "", []string{"hv:decision", "close:human", "kind:repo-write", "need:" + need.ID}, nil, Data{
			"hv_kind": "repo-write", "hv_from": e.actor, "hv_repo_target": target, "hv_repo": i.get("repo"), "hv_repo_common": r.common, "hv_repo_base_commit": i.get("repo_base_commit"), "hv_repo_frame": frameRevision(need),
		})
		if err != nil {
			return err
		}
		if err := e.ledger.update(target, change{meta: Data{"hv_repo_decision": id}}); err != nil {
			return err
		}
		return e.say(Data{"asked": id, "blocks": target})
	})
}

func (e *Engine) checkWorkspaceProofCheckout(i issue, r repository, need issue) error {
	checkout := i
	other := i.get("target_bead")
	if other == "" {
		other = i.get("taken_by")
	}
	if other == "" && i.get("branch") == "" {
		other = parent(i.ID)
	}
	if other != "" {
		var err error
		checkout, err = e.ledger.show(other)
		if err != nil {
			return err
		}
		if owner := checkout.get("taken_by"); owner != "" {
			if owner != parent(checkout.ID) {
				return errors.New("Taken work has an invalid owner")
			}
			checkout, err = e.ledger.show(owner)
			if err != nil {
				return err
			}
		}
	}

	if checkout.get("branch") == "" || !samePath(i.get("workdir"), checkout.get("workdir")) {
		return errors.New("Proof does not refer to its expected managed checkout")
	}
	dir, b := e.nodePaths(checkout)
	if !samePath(dir, checkout.get("workdir")) || b != checkout.get("branch") {
		return errors.New("Proof does not refer to its expected managed checkout")
	}
	if i.role() == "owner" || i.role() == "worker" {
		if err := e.checkRepoWrite(i, need, r); err != nil {
			return err
		}
	}
	return e.validateCheckout(r, dir, b)
}
