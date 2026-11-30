package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func nodeOrder(id string) []int {
	parts := strings.Split(id, ".")
	out := make([]int, 0, len(parts)-1)
	for _, p := range parts[1:] {
		if n, err := strconv.Atoi(p); err == nil {
			out = append(out, n)
		}
	}
	return out
}
func (e *Engine) children(id string) ([]issue, error) {
	c, err := e.ledger.children(id)
	if err != nil {
		return nil, err
	}
	c = slices.DeleteFunc(c, func(i issue) bool { return !i.has("hv:node") })
	slices.SortStableFunc(c, func(a, b issue) int { return slices.Compare(nodeOrder(a.ID), nodeOrder(b.ID)) })
	return c, nil
}
func (e *Engine) subtree(id string) ([]issue, error) {
	i, err := e.ledger.show(id)
	if err != nil {
		return nil, err
	}
	children, err := e.children(i.ID)
	if err != nil {
		return nil, err
	}
	out := []issue{i}
	for _, c := range children {
		nodes, err := e.subtree(c.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, nodes...)
	}
	return out, nil
}

// treeNodes is for display only. Workflow operations like burn still walk
// the full subtree, including unexpected children below leaf roles.
func (e *Engine) treeNodes(id string) ([]issue, error) {
	root, err := e.ledger.show(id)
	if err != nil {
		return nil, err
	}
	var nodes []issue
	seen := map[string]bool{}
	var visit func(issue) error
	visit = func(i issue) error {
		if !safeID(i.ID) || seen[i.ID] {
			return fmt.Errorf("Invalid or repeated node in tree: %q", i.ID)
		}
		seen[i.ID] = true
		nodes = append(nodes, i)
		if i.ID != id && slices.Contains([]string{"planner", "checker", "worker"}, i.role()) {
			return nil
		}
		var children []issue
		if err := e.ledger.query(&children, "list", "--parent", i.ID, "--all", "--label", "hv:node", "--limit", "0"); err != nil {
			return err
		}
		slices.SortStableFunc(children, func(a, b issue) int { return slices.Compare(nodeOrder(a.ID), nodeOrder(b.ID)) })
		for _, child := range children {
			if !child.has("hv:node") || child.ParentID != "" && child.ParentID != i.ID {
				continue
			}
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	return nodes, nil
}

func marks(i issue, withPrefix bool) string {
	var flags []string
	for _, l := range []string{"exhausted", "burned", "accepted"} {
		if i.has("hv:" + l) {
			if withPrefix {
				l = "hv:" + l
			}
			flags = append(flags, l)
		}
	}
	return strings.Join(flags, " ")
}
func (e *Engine) Tree(id string) error {
	roots := []string{id}
	if id == "" {
		roots = nil
		rows, err := e.ledger.list("", "hv:need")
		if err != nil {
			return err
		}
		for _, i := range rows {
			roots = append(roots, i.ID)
		}
	}
	if len(roots) == 0 {
		return e.say("No open requirements")
	}
	live, err := e.terminals(false)
	if err != nil {
		return err
	}
	byAddress := map[string]terminal{}
	for _, t := range live {
		byAddress[t.Address] = t
	}
	var result []string
	for _, id := range roots {
		nodes, err := e.treeNodes(id)
		if err != nil {
			return err
		}
		for _, i := range nodes {
			term := ""
			var rt struct {
				Address string `json:"address"`
			}
			if readJSON(filepath.Join(e.home(i.ID), "runtime.json"), &rt) == nil {
				if t, ok := byAddress[rt.Address]; ok {
					term = t.Address + ":" + t.Name
				}
			}
			var repo string
			if name := i.get("repo"); name != "" {
				repo = "repo:" + name
			}
			parts := []string{strings.Repeat("  ", depth(i.ID)) + i.ID, fallback(i.role(), "-"), repo, i.Status, i.get("verdict"), term, marks(i, true), i.Title}
			if order, ok := metaRecord[[]string](i, "hv_release_order"); ok && parent(i.ID) == "" {
				results, _ := metaRecord[map[string]releaseResult](i, "hv_release_results")
				a, _ := currentAttempt(i)
				r, _ := currentAcceptance(i, a)
				parts = append(parts, "publication:"+publicationState(order, results, r.Inputs))
			}
			parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
			result = append(result, strings.Join(parts, "  "))
		}
		decisions, err := e.ledger.list("", "hv:decision", "need:"+id)
		if err != nil {
			return err
		}
		for _, d := range decisions {
			result = append(result, fmt.Sprintf("  ! %s  waiting for a human decision  %s", d.ID, d.Title))
		}
	}
	return e.say(strings.Join(result, "\n"))
}
func (e *Engine) Inbox() error {
	decisions, err := e.ledger.list("", "close:human")
	if err != nil {
		return err
	}
	if len(decisions) == 0 {
		return e.say("The inbox is empty")
	}
	out := []Data{}
	for _, d := range decisions {
		i, err := e.ledger.show(d.ID)
		if err != nil {
			return err
		}
		out = append(out, Data{"id": i.ID, "kind": i.get("kind"), "from": i.get("from"), "title": i.Title, "detail": i.Description})
	}
	return e.say(out)
}
func (e *Engine) Prime(id string) error {
	id = fallback(id, e.actor)
	if id == "" {
		return errors.New("Run prime from an agent session or provide --node")
	}
	if err := actor(e.actor, id, true); err != nil {
		return err
	}
	i, err := e.ledger.show(id)
	if err != nil {
		return err
	}
	need, err := e.ledger.show(root(id))
	if err != nil {
		return err
	}
	var s strings.Builder
	a, tracked := currentAttempt(i)
	if tracked {
		fmt.Fprintf(&s, "===== Ledger: attempt %d (%s)\n", a.Number, a.ID)
		if r, ok := currentSubmission(i, a); ok {
			fmt.Fprintf(&s, "Submitted: %s; use hv receipt %s to inspect it.\n", r.Verdict, id)
		} else {
			s.WriteString("The current attempt has not submitted a report.\n")
		}
	}
	stale := tracked && a.Frame != frameRevision(need)
	if stale {
		s.WriteString("The brief uses an outdated frame; recheck against the ledger.\n")
	}
	for _, name := range []string{"AGENT.md", "brief.md"} {
		if stale && name == "brief.md" {
			continue
		}
		path := filepath.Join(e.home(id), name)
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			fmt.Fprintf(&s, "Cannot read %s.\n", name)
			continue
		}
		fmt.Fprintf(&s, "===== %s\n%s\n", path, b)
	}
	children, err := e.children(id)
	if err != nil {
		return err
	}
	if len(children) > 0 {
		s.WriteString("===== Direct children\n")
	}
	for _, c := range children {
		f, err := e.ledger.show(c.ID)
		if err != nil {
			return err
		}
		b := ""
		if deps := f.blockers(); len(deps) > 0 {
			b = "blocked:" + strings.Join(deps, ",")
		}
		fmt.Fprintf(&s, "%s  %s  %s  %s  %s  %s\n", f.ID, f.role(), f.Status, f.get("verdict"), b, f.Title)
	}
	_, err = fmt.Fprint(e.out, s.String())
	return err
}
func (e *Engine) Wait(timeout int) error {
	if e.actor == "" || os.Getenv("HC_TERMINAL_ID") == "" {
		return errors.New("hv wait must be called from an hv-managed agent session")
	}
	argv := []string{"wait", "--children", "any", "--json"}
	if timeout > 0 {
		argv = append(argv, "--timeout", strconv.Itoa(timeout))
	}
	var event struct {
		Reason string `json:"reason"`
	}
	if err := e.hc.query(&event, argv...); err != nil {
		return err
	}
	if event.Reason == "" {
		return errors.New("The runtime did not return a wake reason")
	}
	return json.NewEncoder(e.out).Encode(event)
}
func (e *Engine) Inspect(id string, lines int) error {
	i, err := e.ledger.show(id)
	if err != nil {
		return err
	}
	id = i.ID
	if err := actor(e.actor, id, true); err != nil {
		return err
	}
	if !i.has("hv:node") {
		return fmt.Errorf("%s is not an hv node", id)
	}
	var rt struct {
		Address string `json:"address"`
	}
	if err := readJSON(filepath.Join(e.home(id), "runtime.json"), &rt); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s has no agent session", id)
		}
		return err
	}
	if rt.Address == "" {
		return fmt.Errorf("%s has no available agent session", id)
	}
	terms, err := e.terminals(true, "bead="+id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(terms, func(t terminal) bool { return t.Address == rt.Address }) {
		return fmt.Errorf("The session for %s is no longer in the current runtime", id)
	}
	var screen struct {
		Text     string `json:"text"`
		Complete bool   `json:"complete"`
	}
	if err := e.hc.query(&screen, "read", "--json", "--lines", strconv.Itoa(lines), "--", rt.Address); err != nil {
		return err
	}
	return json.NewEncoder(e.out).Encode(Data{"node": id, "text": screen.Text, "complete": screen.Complete})
}
func (e *Engine) Retro(id string) error {
	if e.actor != "" && e.actor != id {
		return errors.New("Only a human or the root owner can run a retrospective")
	}
	return e.lock(func() error {
		nodes, err := e.subtree(id)
		if err != nil {
			return err
		}
		req := nodes[0]
		if !req.has("hv:need") {
			return fmt.Errorf("%s is not a requirement", id)
		}
		var s strings.Builder
		fmt.Fprintf(&s, "# Retrospective: %s - %s\n\n- hv version: %s\n- Requirement statement: %s\n- Data statement: %s\n\n## Nodes\n\n| Node | Role | Persona | Status | Verdict | Failures | Labels |\n|---|---|---|---|---|---|---|\n", id, req.Title, fallback(req.get("version"), "unknown"), fallback(req.get("frame_need"), "(none)"), fallback(req.get("frame_data"), "(none)"))
		var rejections []string
		materialsIncomplete := false
		cited, passed := map[string]int{}, map[string]int{}
		for _, n := range nodes {
			home := fallback(n.get("home"), e.home(n.ID))
			var rt Data
			err := readJSON(filepath.Join(home, "runtime.json"), &rt)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				materialsIncomplete = true
			}
			p := fallback(n.get("persona"), "-")
			if layer := str(rt["persona_layer"]); layer != "" {
				p += fmt.Sprintf(" (%s %s)", layer, str(rt["persona_digest"]))
			}
			fmt.Fprintf(&s, "| %s | %s | %s | %s | %s | %d | %s |\n", n.ID, n.role(), p, n.Status, n.get("verdict"), intValue(n.Meta["hv_fail_count"]), marks(n, false))
			log, err := os.ReadFile(filepath.Join(home, "proof.log"))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				materialsIncomplete = true
			}
			for _, line := range textLines(string(log)) {
				if v, ok := strings.CutPrefix(line, "=> REJECTED:"); ok {
					rejections = append(rejections, "- "+n.ID+": "+strings.TrimSpace(v))
				}
			}
			attempts, err := archived(home)
			if err != nil {
				materialsIncomplete = true
			}
			current := filepath.Join(home, "report.md")
			if a, ok := currentAttempt(n); ok {
				current = filepath.Join(attemptDir(home, a.ID), "report.md")
				entries, err := os.ReadDir(filepath.Join(home, "runs"))
				if err == nil {
					for _, entry := range entries {
						if entry.IsDir() && attemptIDPattern.MatchString(entry.Name()) && entry.Name() != a.ID {
							attempts = append(attempts, filepath.Join(attemptDir(home, entry.Name()), "report.md"))
						}
					}
				} else if !errors.Is(err, fs.ErrNotExist) {
					materialsIncomplete = true
				}
			}
			for _, p := range append([]string{current}, attempts...) {
				b, err := os.ReadFile(p)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					materialsIncomplete = true
					continue
				}
				for _, line := range textLines(string(b)) {
					v, ok := strings.CutPrefix(line, "PRINCIPLES:")
					if !ok {
						continue
					}
					for _, heading := range strings.Split(v, ";") {
						name, _, _ := strings.Cut(strings.ReplaceAll(heading, "->", "→"), "→")
						name = strings.TrimPrefix(strings.TrimSpace(name), "principle-")
						if name == "" {
							continue
						}
						cited[name]++
						if p == current && n.Status == "closed" && (n.get("verdict") == "VERIFIED" || n.get("verdict") == "hypothesis") {
							passed[name]++
						}
					}
				}
			}
		}
		fmt.Fprintf(&s, "\n## Rejection reasons\n\n%s\n", fallback(strings.Join(rejections, "\n"), "(none)"))
		if materialsIncomplete {
			s.WriteString("Some materials were unreadable; these retrospective statistics are incomplete.\n")
		}
		decisions, err := e.ledger.list("open,in_progress,blocked,closed", "hv:decision", "need:"+id)
		if err != nil {
			return err
		}
		s.WriteString("\n## Frame changes and pending decisions\n\n")
		if len(decisions) == 0 {
			s.WriteString("(none)\n")
		}
		for _, d := range decisions {
			f, err := e.ledger.show(d.ID)
			if err != nil {
				return err
			}
			fmt.Fprintf(&s, "- %s (%s, from %s) %s -> %s\n", f.ID, f.get("kind"), f.get("from"), f.Title, fallback(f.CloseReason, "(unanswered)"))
		}
		s.WriteString("\n## Principle references\n\n| Principle | References | References on accepted nodes |\n|---|---|---|\n")
		names := make([]string, 0, len(cited))
		for n := range cited {
			names = append(names, n)
		}
		slices.SortFunc(names, func(a, b string) int {
			if d := cited[b] - cited[a]; d != 0 {
				return d
			}
			return strings.Compare(a, b)
		})
		if len(names) == 0 {
			s.WriteString("| (no references) | 0 | 0 |\n")
		}
		for _, n := range names {
			fmt.Fprintf(&s, "| %s | %d | %d |\n", n, cited[n], passed[n])
		}
		folder := e.home(id)
		proposals := filepath.Join(folder, "proposals")
		if err := os.MkdirAll(proposals, 0755); err != nil {
			return err
		}
		fmt.Fprintf(&s, "\n## Improvement proposals\n\nThe root owner puts proposals in `%s`, with a one-sentence rationale per file.\nOnly a human can add a proposal to the project or global library using `hv promote`.\n", proposals)
		p := filepath.Join(folder, "retro.md")
		if err := write(p, s.String()); err != nil {
			return err
		}
		return e.say(Data{"retro": p, "nodes": len(nodes), "rejections": len(rejections), "decisions": len(decisions), "principles_cited": cited})
	})
}
func (e *Engine) Promote(file, kind, to string, replace bool) error {
	if e.actor != "" {
		return errors.New("Only a human can promote proposals to the persona or playbook library")
	}
	return e.lock(func() error {
		source, err := filepath.Abs(file)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		dir := kind + "s"
		name := ""
		switch kind {
		case "persona":
			name = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
			if !safeName(name) {
				return errors.New("Invalid persona name")
			}
			if _, err := e.resources.parsePersona(name, "proposal", source, raw); err != nil {
				return err
			}
			name += ".toml"
		case "playbook":
			f, err := loadFormula(raw, source, nil, true)
			if err != nil {
				return err
			}
			name = f.Formula + ".formula.toml"
		}
		lib := filepath.Join(e.state, dir)
		if to == "global" {
			lib, err = e.globalLibrary(dir)
			if err != nil {
				return err
			}
		}
		dest := filepath.Join(lib, name)
		prev := ""
		old, err := os.ReadFile(dest)
		if errors.Is(err, fs.ErrNotExist) && to == "global" && e.resources.override == "" {
			old, err = e.resources.read(dir + "/" + name)
		}
		if err == nil {
			if !replace {
				return fmt.Errorf("%s already exists; add --replace to confirm replacement (the old version will be archived)", dest)
			}
			prev = digest(old)
			archive := filepath.Join(e.state, "evolution")
			if err := os.MkdirAll(archive, 0755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(archive, fmt.Sprintf("%d-%s", time.Now().UnixNano(), name)), old, 0644); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(lib, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, raw, 0644); err != nil {
			return err
		}
		entry := Data{"time": time.Now().Format("2006-01-02 15:04:05"), "kind": kind, "name": name, "to": to, "dest": dest, "source": source, "sha256": digest(raw), "previous": prev, "hv_version": Version()}
		return e.logPromotion(entry)
	})
}
