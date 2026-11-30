package harness

import (
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

const (
	Rejected = 2
	Conflict = 3
	Waiting  = 4
)

type Outcome struct {
	Code    int
	Message string
}

func (o *Outcome) Error() string { return o.Message }

type Engine struct {
	exe                   string
	out                   io.Writer
	resources             resources
	project, state, actor string
	policy                Policy
	ledger                ledger
	hc                    sessionRuntime
	workspace             *workspace
	namespace             string
	protected             []string
}

func New(exe string, out io.Writer) *Engine {
	return &Engine{exe: exe, out: out, actor: os.Getenv("HV_BEAD"), resources: resources{os.Getenv("HV_ROOT")}, hc: sessionRuntime{Backend(exe, "hc")}}
}
func (e *Engine) Load() error {
	project, err := detectProject()
	if err != nil {
		return err
	}
	e.project = project
	e.state = filepath.Join(project, ".harness")
	e.ledger = ledger{dir: project, bin: Backend(e.exe, "bd")}
	e.workspace, err = readWorkspace(project)
	if err != nil {
		return err
	}
	var saved struct{ ID, Mode string }
	if err := readJSON(filepath.Join(e.state, "project.json"), &saved); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		if (saved.Mode == "workspace") != (e.workspace != nil) {
			return errors.New("Workspace configuration and initialized ledger disagree; restore the configuration or use a separate workspace (no automatic ledger migration)")
		}
		if saved.Mode == "workspace" && !workspaceID.MatchString(saved.ID) {
			return errors.New("Workspace project.json has an invalid ID")
		}

	}
	if e.workspace != nil {
		e.ledger.dir = workspaceLedger(project)
		e.ledger.private = true
		e.namespace = saved.ID
	}
	var local struct {
		Protected []string `toml:"protected_branches"`
	}
	if err := readTOML(filepath.Join(e.state, "policy.toml"), &local); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		if err := validateProtected(local.Protected); err != nil {
			return err
		}
	}
	e.protected = local.Protected
	if e.actor != "" && !safeID(e.actor) {
		return errors.New("HV_BEAD is not a valid node ID")
	}
	raw, err := e.resources.read("config/policy.toml")
	if err != nil {
		return err
	}
	e.policy, err = loadPolicy(raw)
	return err
}
func Version() string {
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, v := range build.Settings {
			if v.Key == "vcs.revision" && len(v.Value) >= 12 {
				rev := v.Value[:12]
				for _, s := range build.Settings {
					if s.Key == "vcs.modified" && s.Value == "true" {
						return rev + "-dirty"
					}
				}
				return rev
			}
		}
		if build.Main.Version != "" {
			return build.Main.Version
		}
	}
	return "devel"
}
func (e *Engine) say(out any) error {
	if s, ok := out.(string); ok {
		_, err := fmt.Fprintln(e.out, s)
		return err
	}
	enc := json.NewEncoder(e.out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0644)
}
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func (e *Engine) lock(f func() error) error {
	if err := os.MkdirAll(e.state, 0755); err != nil {
		return err
	}
	h, err := os.OpenFile(filepath.Join(e.state, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer h.Close()
	if err := lockFile(h); err != nil {
		return err
	}
	defer unlockFile(h)
	return f()
}
func (e *Engine) home(id string) string {
	return filepath.Join(append([]string{e.state, "agents"}, strings.Split(id, ".")...)...)
}
func (e *Engine) worktree(id string) string { return filepath.Join(e.project, ".worktrees", slug(id)) }
func (e *Engine) projectID() (string, error) {
	var d struct {
		ID string `json:"id"`
	}
	err := readJSON(filepath.Join(e.state, "project.json"), &d)
	if errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("Run hv init first")
	}
	if err == nil && d.ID == "" {
		err = errors.New("project.json is missing a project ID")
	}
	return d.ID, err
}
func (e *Engine) terminals(all bool, labels ...string) ([]terminal, error) {
	id, err := e.projectID()
	if err != nil {
		return nil, err
	}
	return e.hc.terminals(all, append([]string{"hv=1", "project=" + id}, labels...)...)
}
func (e *Engine) Init() error {
	return e.lock(func() error {
		if e.actor != "" {
			return errors.New("Only a human can initialize a project")
		}
		mode := "single-repo"
		if e.workspace != nil {
			mode = "workspace"
			if err := os.MkdirAll(e.ledger.dir, 0700); err != nil {
				return err
			}
			if !directory(filepath.Join(e.ledger.dir, ".git")) {
				if _, err := git(e.ledger.dir, "init", "--quiet", "--template="); err != nil {
					return err
				}
			}
		}
		if !directory(filepath.Join(e.ledger.dir, ".beads")) {
			// Beads' -C expects a ledger that already exists. Bootstrap via cwd.
			args := []string{"init", "--non-interactive", "-q"}
			if e.workspace != nil {
				args = append(args, "--skip-hooks", "--skip-agents")
			}
			if _, err := e.ledger.bootstrap(args...); err != nil {
				return err
			}
		}
		if e.workspace != nil {
			if _, err := e.ledger.list("", "hv:need"); err != nil {
				return fmt.Errorf("Open the private workspace ledger: %w", err)
			}
		}
		if err := os.MkdirAll(filepath.Join(e.state, "agents"), 0755); err != nil {
			return err
		}
		if e.workspace == nil {
			if err := excludeLocal(e.project, ".harness/", ".worktrees/", ".beads/"); err != nil {
				return err
			}
		} else if exists(filepath.Join(e.project, ".git")) {
			if err := excludeLocal(e.project, ".harness/"); err != nil {
				return err
			}
		}
		meta := filepath.Join(e.state, "project.json")
		if !exists(meta) {
			sum := sha1.Sum([]byte(e.project))
			id := fmt.Sprintf("%x", sum[:4])
			if e.workspace != nil {
				id = fmt.Sprintf("%x", sum[:8])
			}
			if err := writeJSON(meta, Data{"id": id, "path": e.project, "mode": mode}); err != nil {
				return err
			}
		}
		id, err := e.projectID()
		if err != nil {
			return err
		}
		return e.say(Data{"project": e.project, "id": id, "mode": mode})
	})
}

func excludeLocal(dir string, names ...string) error {
	common, err := commonDir(dir)
	if err != nil {
		return err
	}
	p := filepath.Join(common, "info", "exclude")
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	lines := textLines(string(b))
	for _, name := range names {
		if !slices.Contains(lines, name) {
			lines = append(lines, name)
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	return write(p, strings.Join(lines, "\n")+"\n")
}

func frameText(need, data string) string { return "Requirement: " + need + "\nData: " + data }
func (e *Engine) Need(title, need, data, base string, spawn bool, tool string, keys ...string) error {
	if e.actor != "" {
		return errors.New("Only a human can create a requirement")
	}
	var id string
	err := e.lock(func() error {
		if _, err := e.projectID(); err != nil {
			return err
		}
		var key string
		if len(keys) > 0 {
			key = strings.TrimSpace(keys[0])
		}
		if key != "" {
			hash := proofDigest(key)
			rows, err := e.ledger.list("open,in_progress,blocked,closed", "hv:need", "key:"+hash)
			if err != nil {
				return err
			}
			if len(rows) != 0 {
				return fmt.Errorf("Requirement key already belongs to Epic %s", rows[0].ID)
			}
		}
		var baseCommit string
		var err error
		if e.workspace != nil {
			if base != "" {
				return errors.New("Set --base separately on each repository owner in a workspace")
			}
		} else {
			if base == "" {
				var err error
				base, err = git(e.project, "rev-parse", "--abbrev-ref", "HEAD")
				if err != nil {
					return err
				}
			}
			baseCommit, err = git(e.project, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
			if err != nil {
				return fmt.Errorf("Invalid base %q: %w", base, err)
			}
		}

		frozen := need != "" && data != ""
		accept := ""
		if frozen {
			accept = frameText(need, data)
		}
		labels := []string{"hv:need", "hv:node", "role:owner"}
		if key != "" {
			labels = append(labels, "key:"+proofDigest(key))
		}
		id, err = e.ledger.create(title, "epic", "", "", accept, labels, nil, Data{"hv_key": key, "hv_role": "owner", "hv_base": base, "hv_frame_need": need, "hv_frame_data": data, "hv_frozen": frozen, "hv_version": Version()})
		if err != nil {
			return err
		}
		w, b := e.worktree(id), branch(id)
		if e.workspace != nil {
			w, b = e.project, ""
		} else if err := ensureWorktree(e.project, w, b, baseCommit); err != nil {
			return err
		}
		if err := e.ledger.update(id, change{meta: Data{"hv_workdir": w, "hv_branch": b, "hv_home": e.home(id)}}); err != nil {
			return err
		}
		return e.say(Data{"need": id, "branch": b, "workdir": w})
	})
	if err == nil && spawn {
		return e.Spawn(id, tool)
	}
	return err
}
func (e *Engine) Frame(id, need, data string) error {
	return e.lock(func() error {
		i, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		if !i.has("hv:need") {
			return fmt.Errorf("%s is not a requirement", id)
		}
		if e.actor != "" {
			if e.actor != id {
				return errors.New("Only the Epic root can set the requirement and data statements")
			}
			if i.Meta["hv_frozen"] == true {
				return errors.New("The statements are already frozen; propose changes in MEANING for a human decision")
			}
		}
		revision := frameRevision(i)
		if i.Meta["hv_frozen"] != true || i.get("frame_need") != need || i.get("frame_data") != data {
			revision++
		}
		meta := Data{"hv_frame_need": need, "hv_frame_data": data, "hv_frozen": true, "hv_frame_revision": revision}
		// The root may freeze the initial frame during its first attempt.
		// A later human change never silently re-stamps an existing attempt.
		if e.actor == id {
			if a, ok := currentAttempt(i); ok && a.ID == os.Getenv("HV_ATTEMPT") {
				if _, submitted := currentSubmission(i, a); !submitted {
					a.Frame = revision
					meta["hv_attempt"] = a
				}
			}
		}
		if err := e.ledger.update(id, change{acceptance: frameText(need, data), meta: meta, note: "FRAME Requirement: " + need + " / Data: " + data}); err != nil {
			return err
		}
		return e.say(Data{"need": id, "frozen": true})
	})
}
func (e *Engine) requireOwner(id string) error {
	if e.actor != id && !(e.actor == "" && parent(id) == "") {
		return fmt.Errorf("Only the owner of %s can change its child structure", id)
	}
	i, err := e.ledger.show(id)
	if err != nil {
		return err
	}
	if i.role() != "owner" {
		return fmt.Errorf("%s is not an owner node", id)
	}
	if i.Status == "closed" {
		return fmt.Errorf("%s is closed", id)
	}
	return nil
}
func (e *Engine) playbook(name, file string) ([]byte, string, error) {
	if file != "" {
		raw, err := os.ReadFile(file)
		return raw, file, err
	}
	if !safeName(name) {
		return nil, "", fmt.Errorf("Invalid playbook name: %s", name)
	}
	file = name + ".formula.toml"
	global, err := e.globalLibrary("playbooks")
	if err != nil {
		return nil, "", err
	}
	for _, p := range []string{filepath.Join(e.state, "playbooks", file), filepath.Join(global, file)} {
		raw, err := os.ReadFile(p)
		if !errors.Is(err, fs.ErrNotExist) {
			return raw, p, err
		}
	}
	raw, err := e.resources.read("playbooks/" + file)
	if errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("Playbook %s not found", name)
	}
	return raw, file, err
}
func (e *Engine) createStep(id, from, target string, s Step, needs, codeNeeds []string) (string, error) {
	labels := append([]string{"hv:node", "role:" + s.Role, "step:" + s.ID}, s.Labels...)
	if s.Persona != "" {
		labels = append(labels, "persona:"+s.Persona)
	}
	meta := Data{"hv_role": s.Role, "hv_proof": s.Meta.Proof, "hv_timeout": s.Meta.Timeout, "hv_size": s.Meta.Size, "hv_step": s.ID, "hv_playbook": from, "hv_persona": s.Persona, "hv_target_bead": target}
	for k, v := range s.binding {
		meta[k] = v
	}
	if len(codeNeeds) > 0 {
		meta["hv_code_needs"] = codeNeeds
	}
	return e.ledger.create(s.Title, "task", id, s.Description, "", labels, needs, meta)
}
func (e *Engine) Expand(id, name, file, size, reason, teamFile string, vars, personas map[string]string) error {
	return e.lock(func() error {
		if strings.TrimSpace(reason) == "" {
			return errors.New("Expansion requires --reason explaining why this playbook was chosen")
		}
		if err := e.requireOwner(id); err != nil {
			return err
		}
		team := struct{ Personas map[string]string }{map[string]string{}}
		if teamFile != "" {
			if err := readTOML(teamFile, &team); err != nil {
				return err
			}
		}
		for k, v := range personas {
			team.Personas[k] = v
		}
		raw, filename, err := e.playbook(name, file)
		if err != nil {
			return err
		}
		f, err := loadFormula(raw, filename, vars, false)
		if err != nil {
			return err
		}
		if err = checkExpand(id, size, f, e.policy); err != nil {
			return err
		}
		p, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		var lanes []issue
		if e.workspace != nil && p.has("hv:need") {
			lanes, err = e.children(id)
			if err != nil {
				return err
			}
		}
		planned := map[string]string{}
		var selected []string
		for n := range team.Personas {
			if !slices.ContainsFunc(f.Steps, func(s Step) bool { return s.ID == n }) {
				return fmt.Errorf("Persona mapping refers to step %s, which is not in playbook %s", n, f.Formula)
			}
		}
		for i := range f.Steps {
			s := &f.Steps[i]
			if p, ok := team.Personas[s.ID]; ok {
				s.Persona = p
			}
			if _, err := e.personaFor(root(id), s.Persona, s.Role, s.ID); err != nil {
				return err
			}
			if err := e.bindStep(p, s, lanes); err != nil {
				return fmt.Errorf("Step %s: %w", s.ID, err)
			}
			name := str(s.binding["hv_repo"])
			if str(s.binding["hv_lane"]) == "yes" {
				lanes = append(lanes, issue{Meta: s.binding})
			}
			for _, dep := range s.Meta.CodeNeeds {
				if e.workspace != nil && (name == "" || planned[dep] != name) {
					return fmt.Errorf("Step %s: hv_code_needs requires the same repository; use needs for cross-repository artifacts", s.ID)
				}
			}
			planned[s.ID] = name
			if s.Persona != "" {
				selected = append(selected, s.ID+"="+s.Persona)
			}
		}
		created := map[string]string{}
		for _, s := range f.Steps {
			var needs []string
			for _, dep := range s.Needs {
				needs = append(needs, created[dep])
			}
			var codeNeeds []string
			for _, dep := range s.Meta.CodeNeeds {
				codeNeeds = append(codeNeeds, created[dep])
			}
			child, err := e.createStep(id, f.Formula, created[s.Meta.Target], s, needs, codeNeeds)
			if err != nil {
				return err
			}
			created[s.ID] = child
		}
		note := fmt.Sprintf("PLAYBOOK %s (%s): %s | TEAM %s", f.Formula, size, reason, fallback(strings.Join(selected, ", "), "all role defaults"))
		if err := e.ledger.update(id, change{note: note, meta: Data{"hv_size": size, "hv_playbook": f.Formula}}); err != nil {
			return err
		}
		return e.say(created)
	})
}
func (e *Engine) Add(id, role, title, desc, proof, size, persona, target string, needs, blocks []string, binding ...string) error {
	return e.lock(func() error {
		if err := e.requireOwner(id); err != nil {
			return err
		}
		if _, err := e.personaFor(root(id), persona, role, title); err != nil {
			return err
		}
		if target != "" {
			if role != "checker" {
				return errors.New("Only a checker can review another node (--review)")
			}
			needs = unique(needs, target)
			slices.Sort(needs)
		}
		if err := checkChild(id, role, e.policy); err != nil {
			return err
		}
		for _, n := range append(slices.Clone(needs), blocks...) {
			if parent(n) != id || !safeID(n) {
				return fmt.Errorf("%s is not a direct child of %s", n, id)
			}
		}
		s := Step{ID: fmt.Sprintf("add-%d", time.Now().Unix()), Role: role, Title: title, Description: desc, Persona: persona}
		s.Meta.Proof = proof
		s.Meta.Size = size
		if len(binding) > 0 {
			s.Meta.Repo = binding[0]
		}
		if len(binding) > 1 {
			s.Meta.Base = binding[1]
		}
		if e.workspace != nil || s.Meta.Repo != "" || s.Meta.Base != "" {
			p, err := e.ledger.show(id)
			if err != nil {
				return err
			}
			var lanes []issue
			if e.workspace != nil && p.has("hv:need") {
				lanes, err = e.children(id)
				if err != nil {
					return err
				}
			}
			if err := e.bindStep(p, &s, lanes); err != nil {
				return err
			}
		}
		bead, err := e.createStep(id, "add", target, s, needs, nil)
		if err != nil {
			return err
		}
		for _, n := range blocks {
			if err := e.ledger.block(n, bead); err != nil {
				return err
			}
		}
		return e.say(Data{"added": bead})
	})
}

func (e *Engine) logPromotion(entry Data) error {
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if err := appendFile(filepath.Join(e.state, "evolution.log"), string(b)+"\n"); err != nil {
		return err
	}
	return e.say(entry)
}
