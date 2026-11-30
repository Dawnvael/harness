package harness

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func workspaceGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	s, err := git(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func workspaceTestRepo(t *testing.T, root, name string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	workspaceGit(t, dir, "init", "-q", "-b", "prd")
	workspaceGit(t, dir, "config", "user.name", "workspace test")
	workspaceGit(t, dir, "config", "user.email", "test@example.invalid")
	workspaceGit(t, dir, "config", "commit.gpgsign", "false")
	if err := write(filepath.Join(dir, "record.txt"), name+"\n"); err != nil {
		t.Fatal(err)
	}
	workspaceGit(t, dir, "add", "record.txt")
	workspaceGit(t, dir, "commit", "-qm", "initial")
	return dir
}

func workspaceManifest(t *testing.T, root, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".harness"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := write(filepath.Join(root, filepath.FromSlash(workspaceFile)), contents); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceGitBindingAndSnapshots(t *testing.T) {
	root, err := canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := workspaceTestRepo(t, root, "app dir")
	ref := workspaceTestRepo(t, root, "reference")
	workspaceManifest(t, root, `primary_repo = "app"
[repos.app]
path = "app dir"
access = "write"
protected_branches = ["prd", "feat-*"]
[repos.read-ref]
path = "reference"
`)
	w, err := readWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if w.Repos["read-ref"].Access != "reference" {
		t.Fatal("unclassified repositories must be read-only")
	}
	e := &Engine{project: root, state: filepath.Join(root, ".harness"), namespace: "test", workspace: w}
	epic := issue{ID: "v-123", Labels: []string{"hv:need", "role:owner"}}
	step := Step{Role: "owner"}
	step.Meta.Repo = "app"
	if err := e.bindStep(epic, &step, nil); err != nil {
		t.Fatal(err)
	}
	lane := issue{ID: epic.ID + ".1", Meta: step.binding}
	commit := workspaceGit(t, app, "rev-parse", "HEAD")
	if lane.get("base") != "prd" || lane.get("repo_base_commit") != commit {
		t.Fatalf("wrong base: %v", step.binding)
	}
	workspaceGit(t, app, "commit", "--allow-empty", "-qm", "new base tip")
	dir, b := e.nodePaths(lane)
	if err := ensureWorktree(app, dir, b, lane.get("repo_base_commit")); err != nil {
		t.Fatal(err)
	}
	if got := workspaceGit(t, dir, "rev-parse", "HEAD"); got != commit {
		t.Fatalf("dispatch silently moved the pinned base: got %s; want %s", got, commit)
	}
	child := Step{Role: "worker"}
	if err := e.bindStep(lane, &child, nil); err != nil || child.binding["hv_repo"] != "app" {
		t.Fatalf("worker did not inherit repository: %v, %v", child.binding, err)
	}
	child.Meta.Repo = "read-ref"
	if err := e.bindStep(lane, &child, nil); err == nil {
		t.Fatal("child switched repositories")
	}
	if err := e.bindStep(epic, &step, []issue{lane}); err == nil {
		t.Fatal("two lanes for the same repository accepted")
	}
	if err := e.validateCheckout(w.Repos["app"], dir, b); err != nil {
		t.Fatal(err)
	}
	if err := e.validateCheckout(w.Repos["read-ref"], dir, b); err == nil {
		t.Fatal("checkout from another repository accepted")
	}
	workspaceGit(t, dir, "switch", "--detach")
	if err := e.validateCheckout(w.Repos["app"], dir, b); err == nil {
		t.Fatal("checkout no longer on managed branch accepted")
	}
	if why := commandRefusal([]string{"git", "checkout", "feat-active"}, e.policyFor(w.Repos["app"])); why == "" {
		t.Fatal("repository branch protection did not reach proof policy")
	}

	pins := map[string]workspaceInput{
		"app":      {Node: lane.ID, Commit: commit, Common: w.Repos["app"].common},
		"read-ref": {Commit: workspaceGit(t, ref, "rev-parse", "HEAD"), Common: w.Repos["read-ref"].common},
	}
	workspaceGit(t, ref, "commit", "--allow-empty", "-qm", "advance reference")
	before := workspaceGit(t, ref, "worktree", "list", "--porcelain")
	proof, cleanup, err := e.proofSnapshots(pins, "app")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if proof.dir != proof.paths["app"] || !slices.Equal(proof.env(), []string{"HV_WT_APP=" + proof.dir, "HV_WT_READ_REF=" + proof.paths["read-ref"]}) {
		t.Fatalf("wrong proof environment: %#v", proof)
	}
	if err := proof.recheck(pins); err != nil {
		t.Fatal(err)
	}
	if err := write(filepath.Join(proof.paths["read-ref"], "record.txt"), "changed"); err != nil {
		t.Fatal(err)
	}
	if err := proof.recheck(pins); err == nil {
		t.Fatal("proof mutation was not detected")
	}
	cleanup()
	if exists(proof.dir) || workspaceGit(t, ref, "worktree", "list", "--porcelain") != before || workspaceGit(t, ref, "status", "--porcelain") != "" {
		t.Fatal("snapshot changed the reference repository or leaked a checkout")
	}
}

func TestWorkspaceRequiresConfiguredSandbox(t *testing.T) {
	root := t.TempDir()
	workspaceManifest(t, root, "require_sandbox = true\n[repos.app]\npath = 'app'\n")
	if _, err := readWorkspace(root); err == nil || !strings.Contains(err.Error(), "sandbox_launcher") {
		t.Fatalf("expected missing launcher to fail closed; got %v", err)
	}
}
