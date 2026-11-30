package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const localManual = ".harness/collaboration/manual.md"

func collabRun(args ...string) (string, error) {
	var out bytes.Buffer
	err := run("hv", args, &out, &out)
	return out.String(), err
}

func collabOK(t *testing.T, args ...string) string {
	t.Helper()
	out, err := collabRun(args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func collabReject(t *testing.T, want string, args ...string) {
	t.Helper()
	out, err := collabRun(args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("%v: wanted %q, got %v\n%s", args, want, err, out)
	}
}

func writeCollabFixture(t *testing.T, root, path, body string) string {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func collabCD(t *testing.T, path string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
}

type shownRule struct {
	ID, Text, Path string
	Line           int
}

type shownManual struct {
	Path, Revision string
	Exists         bool
}

type shownCollab struct {
	Here                  string
	Global, Local         shownManual
	Effective, Suppressed []shownRule
}

func showCollab(t *testing.T) shownCollab {
	t.Helper()
	var state shownCollab
	if err := json.Unmarshal([]byte(collabOK(t, "collab", "show")), &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestPersonalCollaborationRoundTripWithoutWorkflow(t *testing.T) {
	t.Setenv("HV_BEAD", "")
	// Invalid workflow overrides must not affect ordinary collaboration.
	t.Setenv("HV_PROJECT", "does-not-exist")
	t.Setenv("HV_BD", "does-not-exist")
	t.Setenv("HV_HC", "does-not-exist")
	root := t.TempDir()
	t.Setenv("HV_DATA_HOME", filepath.Join(root, "config"))
	globalDraft := writeCollabFixture(t, root, "global.md", "# Manual\r\n\r\n## architecture.order\r\nRecommendation first.\r\n\r\n## progress.report\r\nReport meaningful progress.\r\n")
	localDraft := writeCollabFixture(t, root, "local.md", "## architecture.order\nImpact first.\n\n## deploy.context\nExplain the rollout.\n```md\n## not-a-rule\n```\n")
	newBody := writeCollabFixture(t, root, "new.txt", "Recommend first unless discussing deployment.\n")
	branch := filepath.Join(root, "project", "frontend")
	nested := filepath.Join(branch, "screens")
	other := filepath.Join(root, "project", "backend")
	for _, dir := range []string{nested, other} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}

	collabCD(t, branch)
	if got := showCollab(t); len(got.Effective) != 0 || got.Global.Exists || got.Local.Exists {
		t.Fatalf("new state: %+v", got)
	}
	collabOK(t, "collab", "init", "--global", "--file", globalDraft)
	collabOK(t, "collab", "init", "--file", localDraft)
	collabReject(t, "already exists", "collab", "init", "--file", globalDraft)
	if _, err := os.Stat(filepath.Join(root, "project", filepath.FromSlash(localManual))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("init wrote at the project root instead of the invoking directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(branch, ".beads")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("collaboration created a ledger: %v", err)
	}

	t.Run("descendant and revisions", func(t *testing.T) {
		collabCD(t, nested)
		state := showCollab(t)
		if !strings.HasSuffix(filepath.ToSlash(state.Local.Path), "frontend/"+localManual) || state.Local.Path == state.Here || len(state.Effective) != 3 || state.Effective[0].Text != "Impact first." || state.Effective[1].Line != 6 {
			t.Fatalf("merged manual: %+v", state)
		}
		collabOK(t, "collab", "edit", "architecture.order", "--scope", "local", "--revision", state.Local.Revision, "--operation", "set", "--file", newBody)
		collabReject(t, "changed", "collab", "edit", "deploy.context", "--scope", "local", "--revision", state.Local.Revision, "--operation", "remove")
		updated := showCollab(t)
		if updated.Effective[0].Text != "Recommend first unless discussing deployment." || updated.Effective[2].Text != state.Effective[2].Text {
			t.Fatalf("edit touched the wrong rule: %+v", updated.Effective)
		}
		collabOK(t, "collab", "edit", "architecture.order", "--scope", "local", "--revision", updated.Local.Revision, "--operation", "disable")
		masked := showCollab(t)
		if len(masked.Effective) != 2 || len(masked.Suppressed) != 1 || masked.Suppressed[0].ID != "architecture.order" {
			t.Fatalf("disable did not mask inheritance: %+v", masked)
		}
		collabOK(t, "collab", "edit", "architecture.order", "--scope", "local", "--revision", masked.Local.Revision, "--operation", "remove")
		if restored := showCollab(t); restored.Effective[0].Text != "Recommendation first." || restored.Effective[0].Path != restored.Global.Path {
			t.Fatalf("remove did not restore inheritance: %+v", restored)
		}
		childDraft := writeCollabFixture(t, root, "child.md", "## screen.context\nExplain accessibility context.\n")
		collabOK(t, "collab", "init", "--file", childDraft)
		if nearer := showCollab(t); nearer.Local.Path != nearer.Here || len(nearer.Effective) != 3 || nearer.Effective[2].ID != "screen.context" {
			t.Fatalf("nearer manual did not replace the directory layer: %+v", nearer)
		}
	})

	t.Run("sibling and no managed reads", func(t *testing.T) {
		collabCD(t, other)
		state := showCollab(t)
		if state.Local.Exists || len(state.Effective) != 2 || state.Effective[0].Text != "Recommendation first." {
			t.Fatalf("sibling saw frontend manual: %+v", state)
		}
		t.Setenv("HV_BEAD", "assigned")
		collabReject(t, "user-facing session", "collab", "show")
		collabReject(t, "user-facing session", "collab", "init", "--file", localDraft)
	})
}

func TestPersonalCollaborationGitBoundaryAndPrivateFile(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git unavailable")
	}
	root := t.TempDir()
	t.Setenv("HV_BEAD", "")
	t.Setenv("HV_DATA_HOME", filepath.Join(root, "config"))
	writeCollabFixture(t, root, localManual, "## outside.rule\nDo not inherit through Git roots.\n")
	draft := writeCollabFixture(t, root, "draft.md", "## local.rule\nExplain boundaries.\n")
	dup := writeCollabFixture(t, root, "duplicate.md", "## same.rule\none\n\n## same.rule\ntwo\n")
	nested := filepath.Join(root, "repo", "child")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	collabCD(t, nested)
	git := func(args ...string) []byte {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return out
	}
	git("-C", "..", "init", "-q")
	if state := showCollab(t); state.Local.Exists {
		t.Fatalf("manual escaped the Git boundary: %+v", state)
	}
	collabReject(t, "duplicate rule ID", "collab", "init", "--file", dup)
	collabOK(t, "collab", "init", "--file", draft)
	git("check-ignore", "-q", "--", localManual)
	if out := git("status", "--short", "--untracked-files=all"); len(out) > 0 {
		t.Fatalf("personal data should not appear as untracked: %s", out)
	}
	git("add", "-f", "--", localManual)
	collabReject(t, "must not be tracked", "collab", "show")
	git("rm", "--cached", "--", localManual)
	if err := os.Remove(filepath.Join(nested, filepath.FromSlash(localManual))); err != nil {
		t.Fatal(err)
	}
	// An explicit enclosing workspace marker makes its root the search boundary.
	writeCollabFixture(t, root, ".harness/workspace.toml", "# marker only for collaboration\n")
	if state := showCollab(t); len(state.Effective) != 1 || state.Effective[0].ID != "outside.rule" {
		t.Fatalf("workspace root manual was not inherited: %+v", state)
	}
}

func TestPersonalCollaborationOptInInstaller(t *testing.T) {
	t.Setenv("HV_ROOT", "")
	t.Setenv("HV_BEAD", "")
	root := t.TempDir()
	target := filepath.Join(root, "skills")
	original := "# User rules\r\n\r\nKeep my existing instructions.\r\n"
	instruction := writeCollabFixture(t, root, "CLAUDE.md", original)
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(instruction)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	collabOK(t, "install-skills", target)
	if read() != original {
		t.Fatal("plain install changed the host instructions")
	}
	for _, name := range []string{"collab", "collab-init", "collab-maintain"} {
		if _, err := os.Stat(filepath.Join(target, name, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
	collabOK(t, "install-skills", target, "--enable-collab")
	first := read()
	if !strings.HasPrefix(first, original) || strings.Count(first, "<!-- hv:collab:start -->") != 1 {
		t.Fatal(first)
	}
	collabOK(t, "install-skills", target, "--enable-collab")
	if read() != first {
		t.Fatal("enabling twice changed the instructions")
	}
	changed := strings.Replace(first, "Personal collaboration", "Custom collaboration", 1)
	writeCollabFixture(t, root, "CLAUDE.md", changed)
	collabReject(t, "instructions differ", "install-skills", target, "--enable-collab")
	if read() != changed {
		t.Fatal("installer overwrote edited instructions")
	}
}
