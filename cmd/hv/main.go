package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/pflag"
	"hv.local/hv/internal/harness"
	"hv.local/hv/internal/observerweb"
)

const help = `hv — A collaboration tool for coding agents

Workflow:  need frame expand add take report accept merge rework reopen burn input release
Runtime:  spawn wait inspect receipt tree serve space
Handoff:  prime
Decisions:  ask inbox answer
Evolution:  personas retro promote
Personal collaboration:  collab show | init | edit
Maintenance:  doctor init install-skills link-skills version
Work directory:  project add | list | remove

Run hv <command> --help for usage.
`

type option struct {
	name, def string
	required  bool
	choices   []string
}

func textOptions(names ...string) []option {
	out := make([]option, 0, len(names))
	for _, n := range names {
		out = append(out, option{name: n})
	}
	return out
}
func requiredOptions(names ...string) []option {
	out := textOptions(names...)
	for i := range out {
		out[i].required = true
	}
	return out
}
func choice(name, def string, required bool, choices ...string) option {
	return option{name, def, required, choices}
}

type spec struct {
	usage           string
	min, max        int
	opts            []option
	bools, repeated []string
	intFlag         string
	intDefault      int
	project         bool
}

var specs = map[string]spec{
	"init":           {project: true},
	"need":           {usage: "<title>", min: 1, max: 1, opts: append(textOptions("need-line", "data-line", "base", "key"), choice("tool", "", false, "", "claude", "fake")), bools: []string{"spawn"}, project: true},
	"input":          {usage: "<epic>", min: 1, max: 1, opts: append(requiredOptions("repo"), textOptions("ref")...), project: true},
	"release plan":   {usage: "<epic>", min: 1, max: 1, opts: append(requiredOptions("order"), textOptions("requires")...), project: true},
	"release status": {usage: "<epic>", min: 1, max: 1, project: true},
	"release mark":   {usage: "<epic>", min: 1, max: 1, opts: append(requiredOptions("repo", "commit", "note"), choice("state", "", true, "published", "failed")), project: true},
	"frame":          {usage: "<epic>", min: 1, max: 1, opts: requiredOptions("need-line", "data-line"), project: true},
	"expand":         {usage: "<node>", min: 1, max: 1, opts: append(append(textOptions("playbook", "file", "team"), requiredOptions("reason")...), choice("size", "", true, harness.Sizes...)), repeated: []string{"var", "persona"}, project: true},
	"add":            {usage: "<node>", min: 1, max: 1, opts: append(append(textOptions("description", "needs", "blocks", "persona", "review", "repo", "base"), requiredOptions("title")...), choice("role", "", true, harness.Roles...), choice("proof", "ran", false, harness.ProofTypes...), choice("size", "", false, append([]string{""}, harness.Sizes...)...)), project: true},
	"spawn":          {usage: "<node>", min: 1, max: 1, opts: []option{choice("tool", "", false, "", "claude", "fake")}, project: true},
	"space bind":     {usage: "<epic> <Space ID>", min: 2, max: 2, project: true},
	"space unbind":   {usage: "<epic>", min: 1, max: 1, project: true},
	"take":           {usage: "<node>", min: 1, max: 1, project: true},
	"report":         {opts: append(append(textOptions("node", "attempt", "proof", "premise", "principles", "note", "body-file"), requiredOptions("meaning")...), choice("verdict", "", true, harness.Verdicts...)), project: true},
	"receipt":        {usage: "<node>", min: 1, max: 1, bools: []string{"material"}, project: true},
	"accept":         {usage: "<node>", min: 1, max: 1, project: true},
	"merge":          {usage: "<node>", min: 1, max: 1, project: true},
	"rework":         {usage: "<worker> --review <checker>", min: 1, max: 1, opts: requiredOptions("review"), project: true},
	"reopen":         {usage: "<child>", min: 1, max: 1, project: true},
	"burn":           {usage: "<node>", min: 1, max: 1, opts: requiredOptions("reason"), project: true},
	"ask":            {usage: "<question>", min: 1, max: 1, opts: append(textOptions("repo-node"), choice("kind", "irreversible", false, "irreversible", "meaning")), project: true},
	"answer":         {usage: "<decision>", min: 1, max: 1, opts: append(requiredOptions("choice"), textOptions("text")...), bools: []string{"adopt"}, project: true},
	"serve":          {opts: []option{{name: "listen", def: "127.0.0.1:8787"}}, bools: []string{"global", "runtime", "show-evidence-text"}},
	"project add":    {usage: "[directory]", max: 1, opts: textOptions("name")},
	"project list":   {},
	"project remove": {usage: "<project-key>", min: 1, max: 1},
	"tree":           {usage: "[epic]", max: 1, project: true},
	"inbox":          {project: true},
	"prime":          {opts: textOptions("node"), project: true},
	"personas":       {opts: textOptions("need"), project: true},
	"retro":          {usage: "<epic>", min: 1, max: 1, project: true},
	"promote":        {usage: "<file>", min: 1, max: 1, opts: []option{choice("kind", "", true, "persona", "playbook"), choice("to", "", true, "project", "global")}, bools: []string{"replace"}, project: true},
	"install-skills": {usage: "<skills-directory>", min: 1, max: 1},
	"collab show":    {bools: []string{"details"}},
	"collab init":    {opts: requiredOptions("file"), bools: []string{"global"}},
	"collab edit":    {usage: "<rule-id>", min: 1, max: 1, opts: append(requiredOptions("revision"), choice("scope", "", true, "global", "local"), choice("operation", "", true, "set", "remove", "disable"), option{name: "file"})},
	"link-skills":    {usage: "<skills-directory>", min: 1, max: 1, bools: []string{"all", "remove"}},
	"inspect":        {usage: "<node>", min: 1, max: 1, intFlag: "lines", intDefault: 80, project: true},
	"wait":           {intFlag: "timeout"},
	"doctor":         {},
	"version":        {},
}

type usageError struct{ error }

func main() {
	exe, err := os.Executable()
	if err == nil {
		// Git's Beads-generated hooks also resolve bd through PATH.
		if dir := harness.BundleDir(exe); dir != "" {
			paths := os.Getenv("PATH")
			if !slices.Contains(strings.Split(paths, string(os.PathListSeparator)), dir) {
				err = os.Setenv("PATH", dir+string(os.PathListSeparator)+paths)
			}
		}
	}
	if err == nil {
		err = run(exe, os.Args[1:], os.Stdout, os.Stderr)
	}
	if err == nil {
		return
	}
	var child *exec.ExitError
	if errors.As(err, &child) && child.ExitCode() >= 0 {
		os.Exit(child.ExitCode())
	}
	fmt.Fprintln(os.Stderr, "hv:", err)
	var outcome *harness.Outcome
	if errors.As(err, &outcome) {
		os.Exit(outcome.Code)
	}
	var usage *usageError
	if errors.As(err, &usage) {
		os.Exit(2)
	}
	os.Exit(1)
}
func run(exe string, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || slices.Contains([]string{"--help", "-h", "help"}, args[0]) {
		_, err := io.WriteString(stdout, help)
		return err
	}
	cmd, args := args[0], args[1:]
	switch cmd {
	case "_exec-agent":
		return launchAgent(args)
	case "_fake-agent":
		return fakeAgent(exe)
	case "release":
		if len(args) == 0 || slices.Contains([]string{"--help", "-h", "help"}, args[0]) {
			_, err := io.WriteString(stdout, "Usage: hv release plan <epic> --order repo,repo [--requires epic,epic] | hv release status <epic> | hv release mark <epic> --repo NAME --commit SHA --state published|failed --note TEXT\n")
			return err
		}
		cmd, args = "release "+args[0], args[1:]
	case "collab":
		if len(args) == 0 || slices.Contains([]string{"--help", "-h", "help"}, args[0]) {
			_, err := io.WriteString(stdout, "Usage: hv collab show | init [--global] --file FILE | edit <rule-id> --scope global|local --revision REV --operation set|remove|disable [--file FILE]\nUse --file - for standard input.\n")
			return err
		}
		cmd, args = "collab "+args[0], args[1:]
	case "project":
		if len(args) == 0 || slices.Contains([]string{"--help", "-h", "help"}, args[0]) {
			_, err := io.WriteString(stdout, "Usage: hv project add [directory] [--name name] | hv project list | hv project remove <project-key>\n")
			return err
		}
		cmd, args = "project "+args[0], args[1:]
	case "space":
		usage := "Usage: hv space bind <epic> <Space ID> | hv space unbind <epic>\n"
		if len(args) == 0 || slices.Contains([]string{"--help", "-h", "help"}, args[0]) {
			_, err := io.WriteString(stdout, usage)
			return err
		}
		cmd, args = "space "+args[0], args[1:]
	}
	s, ok := specs[cmd]
	if !ok {
		return &usageError{fmt.Errorf("Unknown command %q; run hv --help", cmd)}
	}
	f := pflag.NewFlagSet(cmd, pflag.ContinueOnError)
	f.SetOutput(stderr)
	f.SortFlags = false
	for _, o := range s.opts {
		info := ""
		if o.required {
			info = "required"
		}
		if len(o.choices) > 0 {
			if info != "" {
				info += "; "
			}
			info += strings.Join(o.choices, ", ")
		}
		if cmd == "serve" && o.name == "listen" {
			info = "loopback IP:port"
		}
		f.String(o.name, o.def, info)
	}
	for _, n := range s.bools {
		info := ""
		if cmd == "serve" {
			switch n {
			case "global":
				info = "Browse all registered projects from one work map"
			case "runtime":
				info = "Query hc sessions when viewing a node"
			case "show-evidence-text":
				info = "Show bounded report or proof excerpts on demand"
			}
		}
		f.Bool(n, false, info)
	}
	for _, n := range s.repeated {
		f.StringArray(n, nil, "key=value; repeatable")
	}
	if s.intFlag != "" {
		f.Int(s.intFlag, s.intDefault, "nonnegative integer")
	}
	f.Usage = func() { fmt.Fprintf(f.Output(), "Usage: hv %s %s [options]\n", cmd, s.usage); f.PrintDefaults() }
	if err := f.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return nil
		}
		return &usageError{err}
	}
	if f.NArg() < s.min || f.NArg() > s.max {
		return &usageError{fmt.Errorf("Usage: hv %s %s", cmd, s.usage)}
	}
	get := func(n string) string { v, _ := f.GetString(n); return v }
	yes := func(n string) bool { v, _ := f.GetBool(n); return v }
	for _, o := range s.opts {
		if o.required && !f.Changed(o.name) {
			return &usageError{fmt.Errorf("Missing --%s", o.name)}
		}
		if len(o.choices) > 0 && !slices.Contains(o.choices, get(o.name)) {
			return &usageError{fmt.Errorf("--%s must be one of: %s", o.name, strings.Join(o.choices, ", "))}
		}
	}
	n := 0
	if s.intFlag != "" {
		n, _ = f.GetInt(s.intFlag)
		if n < 0 {
			return &usageError{fmt.Errorf("--%s must not be negative", s.intFlag)}
		}
	}
	if cmd == "serve" {
		address, err := observerweb.LocalAddress(get("listen"))
		if err != nil {
			return &usageError{err}
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if yes("global") {
			registry, err := harness.OpenProjectRegistry()
			if err != nil {
				return err
			}
			directory := observerweb.NewDirectory(registry, exe, yes("runtime"), yes("show-evidence-text"))
			return observerweb.ServeDirectory(ctx, directory, address, os.Getenv("HV_SERVE_TOKEN"), stdout)
		}
		o, err := harness.OpenObserver(exe, yes("runtime"), yes("show-evidence-text"))
		if err != nil {
			return err
		}
		return observerweb.Serve(ctx, o, address, os.Getenv("HV_SERVE_TOKEN"), stdout)
	}
	if strings.HasPrefix(cmd, "project ") {
		registry, err := harness.OpenProjectRegistry()
		if err != nil {
			return err
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		switch cmd {
		case "project add":
			p, err := registry.Add(f.Arg(0), get("name"))
			if err != nil {
				return err
			}
			return enc.Encode(p)
		case "project list":
			entries, err := registry.List()
			if err != nil {
				return err
			}
			return enc.Encode(entries)
		case "project remove":
			if err := registry.Remove(f.Arg(0)); err != nil {
				return err
			}
			return enc.Encode(map[string]string{"removed": f.Arg(0)})
		}
	}
	node := f.Arg(0)
	e := harness.New(exe, stdout)
	if s.project {
		if err := e.Load(); err != nil {
			return err
		}
	}
	switch cmd {
	case "init":
		return e.Init()
	case "need":
		return e.Need(node, get("need-line"), get("data-line"), get("base"), yes("spawn"), get("tool"), get("key"))
	case "input":
		return e.Input(node, get("repo"), get("ref"))
	case "release plan":
		return e.ReleasePlan(node, ids(get("order")), ids(get("requires")))
	case "release status":
		return e.ReleaseStatus(node)
	case "release mark":
		return e.ReleaseMark(node, get("repo"), get("commit"), get("state"), get("note"))
	case "frame":
		return e.Frame(node, get("need-line"), get("data-line"))
	case "expand":
		playbook, file := get("playbook"), get("file")
		if (playbook == "") == (file == "") {
			return &usageError{errors.New("Specify exactly one of --playbook or --file")}
		}
		raw, _ := f.GetStringArray("var")
		vars, err := pairs(raw)
		if err != nil {
			return err
		}
		raw, _ = f.GetStringArray("persona")
		personas, err := pairs(raw)
		if err != nil {
			return err
		}
		return e.Expand(node, playbook, file, get("size"), get("reason"), get("team"), vars, personas)
	case "add":
		return e.Add(node, get("role"), get("title"), get("description"), get("proof"), get("size"), get("persona"), get("review"), ids(get("needs")), ids(get("blocks")), get("repo"), get("base"))
	case "spawn":
		return e.Spawn(node, get("tool"))
	case "space bind":
		if strings.TrimSpace(f.Arg(1)) == "" {
			return &usageError{errors.New("Space ID must not be empty")}
		}
		return e.SetSpace(node, f.Arg(1))
	case "space unbind":
		return e.SetSpace(node, "")
	case "take":
		return e.Take(node)
	case "report":
		return e.Report(get("node"), get("attempt"), get("body-file"), harness.Report{Verdict: get("verdict"), Proof: get("proof"), Premise: get("premise"), Meaning: get("meaning"), Principles: get("principles"), Note: get("note")})
	case "receipt":
		return e.ReadReceipt(node, yes("material"))
	case "accept":
		return e.Accept(node)
	case "merge":
		return e.Merge(node)
	case "rework":
		return e.Rework(node, get("review"))
	case "reopen":
		return e.Reopen(node)
	case "burn":
		return e.Burn(node, get("reason"))
	case "ask":
		if target := get("repo-node"); target != "" {
			return e.AskRepo(target, node)
		}
		return e.Ask(node, get("kind"))
	case "answer":
		return e.Answer(node, get("choice"), get("text"), yes("adopt"))
	case "tree":
		return e.Tree(node)
	case "inbox":
		return e.Inbox()
	case "prime":
		return e.Prime(get("node"))
	case "personas":
		return e.Personas(get("need"))
	case "retro":
		return e.Retro(node)
	case "promote":
		return e.Promote(node, get("kind"), get("to"), yes("replace"))
	case "install-skills":
		return e.InstallSkills(node, true, false, false)
	case "link-skills":
		return e.InstallSkills(node, yes("all"), true, yes("remove"))
	case "collab show":
		return e.CollabShow(yes("details"))
	case "collab init":
		return e.CollabInit(yes("global"), get("file"))
	case "collab edit":
		return e.CollabEdit(node, get("scope"), get("revision"), get("operation"), get("file"))
	case "inspect":
		return e.Inspect(node, n)
	case "wait":
		return e.Wait(n)
	case "doctor":
		return doctor(exe, stdout, exec.LookPath)
	case "version":
		_, err := fmt.Fprintln(stdout, harness.Version())
		return err
	}
	return fmt.Errorf("Command %s is not implemented", cmd)
}
func ids(s string) []string {
	return slices.DeleteFunc(strings.Split(s, ","), func(s string) bool { return s == "" })
}
func pairs(ss []string) (map[string]string, error) {
	out := map[string]string{}
	for _, s := range ss {
		k, v, ok := strings.Cut(s, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("Expected key=value, got %q", s)
		}
		out[k] = v
	}
	return out, nil
}
func doctor(exe string, stdout io.Writer, lookup func(string) (string, error)) error {
	type check struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Info string `json:"info"`
	}
	rows := []check{{"engine", true, "native Go (embedded assets)"}}
	if root := os.Getenv("HV_ROOT"); root != "" {
		err := harness.CheckResourceOverride(root)
		if err != nil {
			rows[0] = check{"engine", false, err.Error()}
		} else {
			rows[0].Info = "native Go (resource override: " + root + ")"
		}
	}
	ok := rows[0].OK
	for _, name := range []string{"git", "bd", "hc", "claude"} {
		bin := harness.Backend(exe, name)
		p, err := lookup(bin)
		if err != nil {
			p = err.Error()
			ok = false
		}
		rows = append(rows, check{name, err == nil, p})
	}
	if err := json.NewEncoder(stdout).Encode(map[string]any{"ok": ok, "checks": rows}); err != nil {
		return err
	}
	if !ok {
		return errors.New("Missing dependencies; see checks")
	}
	return nil
}
func launchAgent(args []string) error {
	for len(args) > 0 && args[0] != "--" {
		k, v, ok := strings.Cut(args[0], "=")
		if !ok || k == "" {
			return errors.New("Invalid agent environment variable")
		}
		if err := os.Setenv(k, v); err != nil {
			return err
		}
		args = args[1:]
	}
	if len(args) < 2 {
		return errors.New("Missing agent launch command")
	}
	return execAgent(args[1:])
}
