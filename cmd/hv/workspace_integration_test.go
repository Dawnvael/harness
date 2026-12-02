//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"hv.local/hv/internal/harness"
)

func testWorkspaceDelivery(f workspaceFixture) {
	f.repo = filepath.Join(f.tmp, "multi repo")
	f.write(filepath.Join(f.repo, ".harness", "workspace.toml"), `primary_repo = "provider"

[repos.provider]
path = "provider checkout"
access = "write"
protected_branches = ["prd", "feat-*"]

[repos.consumer]
path = "consumer"
access = "reference"

[repos.reference]
path = "reference"
`)
	provider := f
	provider.repo = filepath.Join(f.repo, "provider checkout")
	consumer := f
	consumer.repo = filepath.Join(f.repo, "consumer")
	reference := f
	reference.repo = filepath.Join(f.repo, "reference")
	for _, repo := range []workspaceFixture{provider, consumer, reference} {
		repo.write(filepath.Join(repo.repo, "base.txt"), "x\n")
		repo.ok("", "", "git", "init", "-q", "-b", "prd")
		repo.ok("", "", "git", "config", "user.name", "hv test")
		repo.ok("", "", "git", "config", "user.email", "workspaceFixture@example.invalid")
		repo.ok("", "", "git", "config", "commit.gpgsign", "false")
	}
	provider.write(filepath.Join(provider.repo, "verify.go"), `package main
import ("os"; "path/filepath")
func main() {
    for _, pair := range [][3]string{{"HV_WT_PROVIDER", "provided.txt", "provider"}, {"HV_WT_CONSUMER", "used.txt", "consumer"}, {"HV_WT_REFERENCE", "base.txt", "x\n"}} {
        dir := os.Getenv(pair[0]); b, err := os.ReadFile(filepath.Join(dir, pair[1]))
        if dir == "" || err != nil || string(b) != pair[2] { panic(pair[0] + " missing its expected snapshot") }
    }
}
`)
	for _, repo := range []workspaceFixture{provider, consumer, reference} {
		repo.ok("", "", "git", "add", ".")
		repo.ok("", "", "git", "commit", "-qm", "base")
	}
	f.call("", "", "init")
	provider.call("", "", "init") // discovers the configured non-Git parent
	if _, err := os.Stat(filepath.Join(f.repo, ".git")); !os.IsNotExist(err) {
		f.t.Fatalf("workspace root should remain non-Git, got stat error %v", err)
	}
	for _, repo := range []workspaceFixture{provider, consumer, reference} {
		if out := repo.ok("", "", "git", "status", "--porcelain"); out != "" {
			f.t.Fatalf("initializing the workspace modified %s: %s", repo.repo, out)
		}
	}
	ledger := f
	ledger.repo = filepath.Join(f.repo, ".harness", "ledger")
	epic := decodeWorkspace[map[string]string](f.t, provider.call("", "", "need", "Cross repository delivery", "--need-line", "support both", "--data-line", "keep old rows", "--key", "ORDER-100"))["need"]
	other := f.need("Independent ERP change")
	f.reject("", 1, epic, "need", "duplicate", "--key", "ORDER-100")
	lane := func(epic, repo string) string {
		return decodeWorkspace[map[string]string](f.t, f.call("", "", "add", epic, "--title", repo, "--role", "owner", "--repo", repo))["added"]
	}
	pnode := lane(epic, "provider")
	cnode := lane(epic, "consumer")
	otherNode := lane(other, "provider")
	f.reject(epic, 1, "already has an owner", "add", epic, "--title", "duplicate", "--role", "owner", "--repo", "provider")
	f.reject(epic, 1, "not a direct child", "add", epic, "--title", "bad dependency", "--role", "checker", "--needs", otherNode)
	f.reject(epic, 4, "read-only", "spawn", cnode)
	if out := consumer.ok("", "", "git", "branch", "--list", "hv/*"); out != "" {
		f.t.Fatalf("unauthorized reference branch: %s", out)
	}
	decision := decodeWorkspace[map[string]string](f.t, f.call(epic, "", "ask", "Write the consumer adapter only", "--repo-node", cnode))["asked"]
	f.call("", "", "answer", decision, "--choice", "approve")
	f.call("", "", "input", epic, "--repo", "reference")

	worker := decodeWorkspace[map[string]string](f.t, f.call(pnode, "", "add", pnode, "--role", "worker", "--title", "write provider contract"))["added"]
	checker := decodeWorkspace[map[string]string](f.t, f.call(pnode, "", "add", pnode, "--role", "checker", "--title", "review provider diff", "--review", worker, "--proof", "file"))["added"]
	fileProof := func(path string) string { return "ran: git ls-files --error-unmatch " + path }
	writeFile := func(path, content string) [][]string {
		return [][]string{{"@write", path, content}, {"git", "add", path}, {"git", "commit", "-qm", "delivery"}}
	}
	plan := f.plan("workspace", map[string]workspaceAgent{
		pnode: {Actions: [][]string{
			{"hv", "spawn", worker}, {"hc", "wait", "{term:1:worker}"}, {"hv", "accept", worker},
			{"hv", "spawn", checker}, {"hc", "wait", "{term:2:checker}"}, {"hv", "accept", checker}, {"hv", "merge", worker},
		}, Reports: []map[string]string{workspaceReport("VERIFIED", fileProof("provided.txt"))}},
		worker:    {Actions: writeFile("provided.txt", "provider"), Reports: []map[string]string{workspaceReport("VERIFIED", fileProof("provided.txt"))}},
		checker:   {Reports: []map[string]string{workspaceReport("VERIFIED", "provided.txt:1")}},
		cnode:     {Actions: writeFile("used.txt", "consumer"), Reports: []map[string]string{workspaceReport("VERIFIED", fileProof("used.txt"))}},
		otherNode: {Reports: []map[string]string{workspaceReport("VERIFIED", fileProof("base.txt"))}},
		epic:      {Reports: []map[string]string{workspaceReport("VERIFIED", "ran: go run ./verify.go")}},
	})
	for _, node := range []string{pnode, cnode} {
		f.call(epic, plan, "spawn", node)
		f.wait(node, "owner")
		f.call(epic, "", "accept", node)
	}
	f.call(other, plan, "spawn", otherNode)
	f.wait(otherNode, "owner")
	if pBranch, oBranch := ledger.metadata(pnode)["hv_branch"], ledger.metadata(otherNode)["hv_branch"]; pBranch == oBranch {
		f.t.Fatalf("different epics share a repository branch: %v", pBranch)
	}
	f.call(other, "", "burn", otherNode, "--reason", "fixture cleanup")

	f.call("", plan, "spawn", epic)
	f.wait(epic, "owner")
	f.reject("", 4, "Run hv merge", "accept", epic)
	p := decodeWorkspace[map[string]string](f.t, f.call(epic, "", "merge", pnode))["commit"]
	c := decodeWorkspace[map[string]string](f.t, f.call(epic, "", "merge", cnode))["commit"]
	f.call("", "", "release", "plan", other, "--order", "provider", "--requires", epic)
	f.reject("", 1, "form a cycle", "release", "plan", epic, "--order", "provider,consumer", "--requires", other)
	f.call("", "", "release", "plan", epic, "--order", "provider,consumer")
	f.reject("", 4, "has not passed Epic acceptance", "release", "mark", epic, "--repo", "provider", "--commit", p, "--state", "published", "--note", "test evidence")
	out, stderr, code := f.execute("", "", f.hv, "accept", epic)
	if code != 0 {
		log, _ := os.ReadFile(filepath.Join(f.repo, ".harness", "agents", epic, "proof.log"))
		f.t.Fatalf("compound proof exited %d:\n%s\n%s\n%s", code, out, stderr, log)
	}
	f.contains(out, p, c, "reference")
	if tree := f.call("", "", "tree", epic); strings.Contains(tree, other) || !strings.Contains(tree, cnode) {
		f.t.Fatalf("tree crossed Epic roots or lost its repository lane:\n%s", tree)
	}
	if receipt := ledger.metadata(epic)["hv_acceptance"].(map[string]any); receipt["inputs"] == nil || receipt["commit"] != "" {
		f.t.Fatalf("expected a combination receipt, got %#v", receipt)
	}
	f.reject("", 4, "before consumer", "release", "mark", epic, "--repo", "consumer", "--commit", c, "--state", "published", "--note", "test evidence")
	mark := func(name, commit, state string) string {
		return f.call("", "", "release", "mark", epic, "--repo", name, "--commit", commit, "--state", state, "--note", "test evidence")
	}
	f.contains(mark("provider", p, "published"), `"publication": "partial"`)
	f.contains(mark("consumer", c, "failed"), `"publication": "partial"`)
	f.contains(mark("consumer", c, "published"), `"publication": "published"`)
	f.contains(f.call("", "", "tree", epic), "publication:published")
	f.contains(f.call("", "", "release", "status", epic), `"proof_current": true`, `"publication": "published"`)
	f.call(epic, "", "reopen", cnode)
	f.reject("", 4, "must be accepted", "release", "mark", epic, "--repo", "consumer", "--commit", c, "--state", "published", "--note", "test evidence")
	if got := provider.ok("", "", "git", "branch", "--show-current"); strings.TrimSpace(got) != "prd" {
		f.t.Fatalf("business checkout changed branch: %s", got)
	}
}

func TestWorkspaceDelivery(t *testing.T) { testWorkspaceDelivery(newWorkspaceFixture(t)) }

func newWorkspaceFixture(t *testing.T) workspaceFixture {
	t.Helper()
	tool := func(env, name string) string {
		if p := os.Getenv(env); env != "" && p != "" {
			name = p
		}
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("workspace integration requires %s: %v", name, err)
		}
		p, err = filepath.Abs(p)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	bd, hc := tool("HV_BD", "bd"), tool("HV_HC", "hc")
	tool("", "git")
	base := ""
	if runtime.GOOS == "darwin" {
		base = "/tmp" // short Unix-domain socket paths
	}
	tmp, err := os.MkdirTemp(base, "hv-ws-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	bin := filepath.Join(tmp, "hv")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build hv: %v\n%s", err, out)
	}
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(strings.ToUpper(entry), "=")
		return strings.HasPrefix(key, "HV_") || strings.HasPrefix(key, "HC_")
	})
	for _, d := range []string{"state", "run", "config"} {
		if err := os.Mkdir(filepath.Join(tmp, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	env = append(env, "HV_BD="+bd, "HV_HC="+hc, "HV_TOOL=fake", "HV_DATA_HOME="+filepath.Join(tmp, "data"),
		"HC_SESSION="+filepath.Base(tmp), "XDG_STATE_HOME="+filepath.Join(tmp, "state"),
		"XDG_CONFIG_HOME="+filepath.Join(tmp, "config"), "XDG_RUNTIME_DIR="+filepath.Join(tmp, "run"))
	f := workspaceFixture{t: t, tmp: tmp, repo: tmp, hv: bin, bd: bd, hc: hc, env: env}
	t.Cleanup(func() { f.execute("", "", hc, "server", "stop") })
	return f
}

type workspaceFixture struct {
	t                     *testing.T
	tmp, repo, hv, bd, hc string
	env                   []string
}

type workspaceAgent struct {
	Actions [][]string          `json:"actions,omitempty"`
	Reports []map[string]string `json:"reports,omitempty"`
}

func (f workspaceFixture) execute(actor, plan, bin string, args ...string) (string, string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = f.repo
	cmd.Env = append(slices.Clone(f.env), "HV_BEAD="+actor, "HV_FAKE_PLAN="+plan)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		f.t.Fatalf("%v timed out: %s\n%s", args, out, stderr.String())
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), stderr.String(), exit.ExitCode()
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return string(out), stderr.String(), 0
}

func (f workspaceFixture) ok(actor, plan, bin string, args ...string) string {
	f.t.Helper()
	out, stderr, code := f.execute(actor, plan, bin, args...)
	if code != 0 {
		f.t.Fatalf("%v -> %d:\n%s\n%s", args, code, out, stderr)
	}
	return out
}

func (f workspaceFixture) call(actor, plan string, args ...string) string {
	f.t.Helper()
	return f.ok(actor, plan, f.hv, args...)
}

func (f workspaceFixture) reject(actor string, want int, message string, args ...string) {
	f.t.Helper()
	out, stderr, code := f.execute(actor, "", f.hv, args...)
	if code != want || !strings.Contains(stderr, message) {
		f.t.Fatalf("%v -> %d; expected %d and %q:\n%s\n%s", args, code, want, message, out, stderr)
	}
}

func (f workspaceFixture) write(path, contents string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		f.t.Fatal(err)
	}
}

func (f workspaceFixture) need(title string) string {
	f.t.Helper()
	return decodeWorkspace[map[string]string](f.t, f.call("", "", "need", title, "--need-line", "Verify code", "--data-line", "Use fixture data"))["need"]
}

func (f workspaceFixture) plan(name string, plan map[string]workspaceAgent) string {
	f.t.Helper()
	b, err := json.Marshal(plan)
	if err != nil {
		f.t.Fatal(err)
	}
	path := filepath.Join(f.tmp, name+".json")
	f.write(path, string(b))
	return path
}

func (f workspaceFixture) wait(id, role string) {
	f.t.Helper()
	for n := 0; n < 3; n++ {
		v := decodeWorkspace[struct {
			Ended bool
			Code  int `json:"exit_code"`
		}](f.t, f.ok("", "", f.hc, "wait", harness.TerminalName(id, role), "--timeout", "60", "--json"))
		if v.Ended && v.Code == 0 {
			return
		}
		if v.Ended {
			break
		}
	}
	p := append([]string{f.repo, ".harness", "agents"}, strings.Split(id, ".")...)
	log, _ := os.ReadFile(filepath.Join(append(p, "fake.log")...))
	f.t.Fatalf("agent %s did not finish successfully:\n%s", id, log)
}

func (f workspaceFixture) metadata(id string) map[string]any {
	f.t.Helper()
	return decodeWorkspace[[]struct {
		Meta map[string]any `json:"metadata"`
	}](f.t, f.ok("", "", f.bd, "show", id, "--json"))[0].Meta
}

func (f workspaceFixture) contains(text string, expected ...string) {
	f.t.Helper()
	for _, s := range expected {
		if !strings.Contains(text, s) {
			f.t.Fatalf("missing %q in:\n%s", s, text)
		}
	}
}

func decodeWorkspace[T any](t *testing.T, text string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	return value
}

func workspaceReport(verdict, proof string) map[string]string {
	return map[string]string{"verdict": verdict, "proof": proof}
}
