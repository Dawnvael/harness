//go:build integration

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The original proof only tests that the file exists. The review catches its
// incorrect content; a second, previously accepted review must not clear merge.
func TestReviewReworkLoop(t *testing.T) {
	t.Run("delegated", func(t *testing.T) { testReviewReworkLoop(t, false) })
	t.Run("taken", func(t *testing.T) { testReviewReworkLoop(t, true) })
}

func testReviewReworkLoop(t *testing.T, taken bool) {
	f := newWorkspaceFixture(t)
	f.repo = filepath.Join(f.tmp, "repo")
	f.write(filepath.Join(f.repo, "base.txt"), "base\n")
	f.ok("", "", "git", "init", "-q", "-b", "main")
	f.ok("", "", "git", "config", "user.name", "fixture")
	f.ok("", "", "git", "config", "user.email", "fixture@example.invalid")
	f.ok("", "", "git", "config", "commit.gpgsign", "false")
	f.ok("", "", "git", "add", "base.txt")
	f.ok("", "", "git", "commit", "-qm", "base")
	f.call("", "", "init")
	owner := f.need("Review a user-visible answer")
	add := func(role string, args ...string) string {
		return decodeWorkspace[map[string]string](t, f.call(owner, "", append([]string{"add", owner, "--role", role, "--title", role}, args...)...))["added"]
	}
	worker := add("worker")
	review := add("checker", "--review", worker, "--proof", "file")
	other := add("checker", "--review", worker, "--proof", "file")
	const symptom = "Reading answer.txt: expected blue, observed red."
	run := func(id, role string, actions [][]string, report map[string]string) {
		path := f.plan("step", map[string]workspaceAgent{id: {Actions: actions, Reports: []map[string]string{report}}})
		f.call(owner, path, "spawn", id)
		f.wait(id, role)
	}
	change := func(text string) [][]string {
		return [][]string{{"@write", "answer.txt", text + "\n"}, {"git", "add", "answer.txt"}, {"git", "commit", "-qm", "answer: " + text}}
	}
	implement := func(text, proof string) {
		if !taken {
			run(worker, "worker", change(text), workspaceReport("VERIFIED", proof))
			return
		}
		step := decodeWorkspace[struct {
			Workdir string
			Attempt string `json:"attempt_id"`
		}](t, f.call(owner, "", "take", worker))
		f.write(filepath.Join(step.Workdir, "answer.txt"), text+"\n")
		f.ok("", "", "git", "-C", step.Workdir, "add", "answer.txt")
		f.ok("", "", "git", "-C", step.Workdir, "commit", "-qm", "answer: "+text)
		f.call(owner, "", "report", "--node", worker, "--attempt", step.Attempt, "--verdict", "VERIFIED", "--meaning", "unchanged", "--proof", proof)
	}
	pass := workspaceReport("VERIFIED", "answer.txt:1")
	implement("red", "ran: git ls-files --error-unmatch answer.txt")
	f.call(owner, "", "accept", worker)
	run(other, "checker", nil, pass)
	f.call(owner, "", "accept", other)
	run(review, "checker", [][]string{{"git", "grep", "-q", "^red$", "--", "answer.txt"}}, map[string]string{"verdict": "conflict", "body": symptom})
	f.reject(owner, 2, "conflict", "accept", review)
	if !taken {
		f.reject(owner, 1, "waiting for review", "merge", worker)
	}
	oldSHA := decodeWorkspace[struct{ Verification struct{ Commit string } }](t, f.call(owner, "", "receipt", worker)).Verification.Commit
	f.reject("", 1, "direct owner", "rework", worker, "--review", review)
	f.reject(owner, 1, "rejected review conflict", "rework", worker, "--review", other)
	next := "hv spawn "
	if taken {
		next = "hv take "
	}
	f.contains(f.call(owner, "", "rework", worker, "--review", review), next+worker)
	f.reject(owner, 1, "no report", "accept", worker)
	implement("blue", "ran: git grep -q ^blue$ -- answer.txt")
	brief := func(id string) string {
		path := append([]string{f.repo, ".harness", "agents"}, strings.Split(id, ".")...)
		b, err := os.ReadFile(filepath.Join(append(path, "brief.md")...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	f.contains(brief(worker), symptom, oldSHA)
	f.call(owner, "", "accept", worker)
	if !taken {
		f.reject(owner, 1, "waiting for review", "merge", worker)
	}
	run(review, "checker", [][]string{{"git", "grep", "-q", "^blue$", "--", "answer.txt"}}, pass)
	f.contains(brief(review), symptom)
	f.call(owner, "", "accept", review)
	if taken {
		// The implementation is on the owner branch already. The gate moves
		// to owner acceptance; there is deliberately no worker merge here.
		path := f.plan("owner-proof", map[string]workspaceAgent{owner: {Reports: []map[string]string{workspaceReport("VERIFIED", "ran: git grep -q ^blue$ -- answer.txt")}}})
		f.call("", path, "spawn", owner)
		f.wait(owner, "owner")
		f.reject("", 4, "current worker attempt", "accept", owner)
	} else {
		f.reject(owner, 4, "current worker attempt", "merge", worker)
	}
	f.call(owner, "", "reopen", other)
	f.reject(owner, 4, "redispatch", "accept", other)
	run(other, "checker", nil, pass)
	f.call(owner, "", "accept", other)
	if taken {
		f.call("", "", "accept", owner)
	} else {
		f.call(owner, "", "merge", worker)
	}
	target := f.metadata(owner)["hv_branch"].(string)
	f.ok("", "", "git", "merge-base", "--is-ancestor", oldSHA, target)
	if got := strings.TrimSpace(f.ok("", "", "git", "show", target+":answer.txt")); got != "blue" {
		t.Fatalf("delivered %q", got)
	}
}
