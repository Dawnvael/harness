package main

// The scripted agent lets integration tests exercise the compiled CLI without a model or Python.
import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hv.local/hv/internal/harness"
)

var termPlaceholder = regexp.MustCompile(`\{term:([^:}]+):([^}]+)\}`)

func fakeAgent(exe string) error {
	path := os.Getenv("HV_FAKE_PLAN")
	if path == "" {
		return errors.New("The fake agent requires HV_FAKE_PLAN")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	type plan struct {
		Actions [][]string
		Reports []map[string]string
		Sleep   float64
	}
	var plans map[string]plan
	if err = json.Unmarshal(b, &plans); err != nil {
		return err
	}
	node, role, home := os.Getenv("HV_BEAD"), os.Getenv("HV_ROLE"), os.Getenv("HV_HOME")
	if node == "" || home == "" {
		return errors.New("The fake agent requires a node and a home directory")
	}
	p, ok := plans[node]
	if !ok {
		p, ok = plans[os.Getenv("HV_PERSONA")]
	}
	if !ok {
		p = plans[role]
	}
	log, err := os.OpenFile(filepath.Join(home, "fake.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer log.Close()
	fmt.Fprintf(log, "start %s role=%s term=%s\n", node, role, os.Getenv("HC_TERMINAL_ID"))
	fill := func(s string) string {
		s = strings.NewReplacer("{bead}", node, "{need}", os.Getenv("HV_NEED"), "{home}", home).Replace(s)
		return termPlaceholder.ReplaceAllStringFunc(s, func(token string) string {
			m := termPlaceholder.FindStringSubmatch(token)
			return harness.TerminalName(node+"."+m[1], m[2])
		})
	}
	command := func(raw []string) error {
		if len(raw) == 0 {
			return errors.New("Empty fake action")
		}
		argv := make([]string, len(raw))
		for i, v := range raw {
			argv[i] = fill(v)
		}
		name, optional := strings.CutPrefix(argv[0], "?")
		if name == "@write" {
			if len(argv) != 3 {
				return errors.New("@write requires a path and content")
			}
			return os.WriteFile(argv[1], []byte(argv[2]), 0644)
		}
		if name == "hv" {
			name = exe
		} else {
			name = harness.Backend(exe, name)
		}
		var out, errOut strings.Builder
		cmd := exec.Command(name, argv[1:]...)
		cmd.Stdout = &out
		cmd.Stderr = &errOut
		err := cmd.Run()
		code := 0
		var ex *exec.ExitError
		if errors.As(err, &ex) {
			code = ex.ExitCode()
		} else if err != nil {
			code = 1
		}
		fmt.Fprintf(log, "$ %s\n-> %d\n%s%s", strings.Join(argv, " "), code, out.String(), errOut.String())
		if optional {
			return nil
		}
		return err
	}
	time.Sleep(time.Duration(p.Sleep * float64(time.Second)))
	for _, a := range p.Actions {
		if err := command(a); err != nil {
			fmt.Fprintln(log, "action failed; stopping")
			return err
		}
	}
	if len(p.Reports) > 0 {
		number, _ := strconv.Atoi(os.Getenv("HV_ATTEMPT_NUMBER"))
		r := p.Reports[min(max(0, number-1), len(p.Reports)-1)]
		meaning := r["meaning"]
		if meaning == "" {
			meaning = "unchanged"
		}
		args := []string{"hv", "report", "--verdict", r["verdict"], "--proof", r["proof"], "--meaning", meaning, "--premise", r["premise"], "--principles", r["principles"], "--note", r["note"]}
		body, specified := r["body"]
		if !specified && (role == "planner" || role == "checker") {
			body = "Fake agent review material: app.txt:1."
		}
		if body != "" {
			file := filepath.Join(home, "fake-material.md")
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				return err
			}
			args = append(args, "--body-file", file)
		}
		if err := command(args); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(log, "done")
	return err
}
