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
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

var Roles = []string{"owner", "planner", "checker", "worker"}
var Sizes = []string{"unit", "run", "program"}
var ProofTypes = []string{"ran", "file", "file-or-hypothesis"}
var Verdicts = []string{"VERIFIED", "NOT VERIFIED", "INCONCLUSIVE", "conflict", "hypothesis"}
var roleShort = map[string]string{"owner": "ow", "planner": "pl", "checker": "ck", "worker": "wk"}
var slugPattern = regexp.MustCompile(`[^a-z0-9_-]`)
var fileProof = regexp.MustCompile(`(?s)^(.+?):([0-9]+)$`)
var meaningPattern = regexp.MustCompile(`(?s)^(?:changed\s+)?(need|data)\s*:\s*(.+)$`)
var templateVar = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

type Data = map[string]any

type Policy struct {
	MaxDepth    int `toml:"max_depth"`
	MaxChildren int `toml:"max_live_children"`
	MaxTotal    int `toml:"max_live_total"`
	MaxFailures int `toml:"max_failures"`
	Timeout     int `toml:"proof_timeout"`
	Proof       struct {
		Programs []string `toml:"deny_programs"`
		Patterns []string `toml:"deny_patterns"`
		Env      []string `toml:"env_passthrough"`
	}
	Agent struct {
		Tools []string `toml:"disallowed_tools"`
	}
}

func loadPolicy(data []byte) (Policy, error) {
	p := Policy{MaxDepth: 3, MaxChildren: 3, MaxTotal: 6, MaxFailures: 2, Timeout: 60}
	p.Proof.Env = []string{"PATH", "HOME"}
	err := toml.Unmarshal(data, &p)
	return p, err
}
func parent(id string) string {
	if i := strings.LastIndexByte(id, '.'); i >= 0 {
		return id[:i]
	}
	return ""
}
func root(id string) string { s, _, _ := strings.Cut(id, "."); return s }
func depth(id string) int   { return strings.Count(id, ".") }
func slug(id string) string {
	return slugPattern.ReplaceAllString(strings.ToLower(strings.ReplaceAll(id, ".", "-")), "-")
}
func branch(id string) string { return "hv/" + slug(id) }
func TerminalName(id, role string) string {
	s := slug(id) + "-" + roleShort[role]
	if len(s) > 32 {
		s = strings.TrimLeft(s[len(s)-32:], "-_")
	}
	return s
}
func actor(a, target string, self bool) error {
	if a == "" {
		if parent(target) == "" {
			return nil
		}
		return fmt.Errorf("%s is managed by its parent %s; humans directly manage only Epic roots", target, parent(target))
	}
	if parent(target) == a || self && a == target {
		return nil
	}
	return fmt.Errorf("%s is not the parent of %s; you can only manage your direct children", a, target)
}
func fallback(v, d string) string {
	if v == "" {
		return d
	}
	return v
}
func exists(p string) bool    { _, err := os.Stat(p); return err == nil }
func regular(p string) bool   { info, err := os.Stat(p); return err == nil && info.Mode().IsRegular() }
func directory(p string) bool { info, err := os.Stat(p); return err == nil && info.IsDir() }
func safeName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\:\x00")
}
func safeID(s string) bool {
	for _, part := range strings.Split(s, ".") {
		if !safeName(part) {
			return false
		}
	}
	return true
}
func readTOML(p string, out any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return toml.Unmarshal(b, out)
}
func appendFile(p, s string) error {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(s)
	return errors.Join(err, f.Close())
}
func write(p, s string) error { return os.WriteFile(p, []byte(s), 0644) }
func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
func intValue(v any) int { n, _ := strconv.Atoi(str(v)); return n }
func textLines(s string) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
}
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

type Report struct{ Verdict, Proof, Premise, Meaning, Principles, Note, Body string }

func (r Report) header() string {
	return fmt.Sprintf("VERDICT: %s\nPROOF: %s\nPREMISE: %s\nMEANING: %s\nPRINCIPLES: %s\nNOTE: %s", r.Verdict, r.Proof, r.Premise, r.Meaning, r.Principles, r.Note)
}
func (r Report) render() string {
	if body := strings.TrimSpace(r.Body); body != "" {
		return r.header() + "\n\n" + body + "\n"
	}
	return r.header() + "\n"
}
func parseReport(s string) (Report, error) {
	var r Report
	fields := map[string]*string{"VERDICT": &r.Verdict, "PROOF": &r.Proof, "PREMISE": &r.Premise, "MEANING": &r.Meaning, "PRINCIPLES": &r.Principles, "NOTE": &r.Note}
	lines := textLines(s)
	i := 0
	for ; i < len(lines); i++ {
		k, v, ok := strings.Cut(lines[i], ":")
		p := fields[strings.TrimSpace(k)]
		if !ok || p == nil {
			break
		}
		*p = strings.TrimSpace(v)
	}
	r.Body = strings.TrimSpace(strings.Join(lines[i:], "\n"))
	if r.Verdict == "" || r.Meaning == "" {
		return r, errors.New("The report is missing a VERDICT or MEANING line")
	}
	return r, nil
}
func parseMeaning(s string) (string, string, error) {
	s = strings.TrimSpace(s)
	if s == "unchanged" {
		return s, "", nil
	}
	if m := meaningPattern.FindStringSubmatch(s); m != nil && strings.TrimSpace(m[2]) != "" {
		return m[1], strings.TrimSpace(m[2]), nil
	}
	return "", "", errors.New("MEANING must be unchanged, 'need: <new requirement statement>', or 'data: <new data statement>'")
}

type proof struct {
	kind string
	argv []string
	path string
	line int
}

func parseProof(s string) (proof, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "ran:"); ok {
		argv, err := splitProof(strings.TrimSpace(rest))
		if err != nil {
			return proof{}, err
		}
		if len(argv) == 0 || argv[0] == "" {
			return proof{}, errors.New("ran: is missing a command")
		}
		return proof{kind: "ran", argv: argv}, nil
	}
	if m := fileProof.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[2])
		return proof{kind: "file", path: m[1], line: n}, err
	}
	return proof{}, errors.New("Proof must be ran:<command> or file:line")
}

// POSIX shlex-style tokenization only; no expansion, shell, or comments.
func splitProof(s string) ([]string, error) {
	var argv []string
	var b strings.Builder
	var quote byte
	started := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == 0 && strings.ContainsRune(" \t\r\n", rune(c)) {
			if started {
				argv = append(argv, b.String())
				b.Reset()
				started = false
			}
			continue
		}
		started = true
		if c == quote && quote != 0 {
			quote = 0
			continue
		}
		if quote == 0 && (c == '\'' || c == '"') {
			quote = c
			continue
		}
		if c == '\\' && quote != '\'' {
			if i+1 == len(s) {
				return nil, errors.New("The proof command ends with an incomplete escape")
			}
			next := s[i+1]
			if quote == 0 || next == '\\' || next == '"' {
				i++
				c = next
			}
		}
		b.WriteByte(c)
	}
	if quote != 0 {
		return nil, errors.New("The proof command has an unclosed quote")
	}
	if started {
		argv = append(argv, b.String())
	}
	return argv, nil
}
func checkProof(r Report, role, expected string) (proof, error) {
	if !slices.Contains(Verdicts, r.Verdict) {
		return proof{}, fmt.Errorf("Unknown verdict %q", r.Verdict)
	}
	if _, _, err := parseMeaning(r.Meaning); err != nil {
		return proof{}, err
	}
	if r.Verdict == "hypothesis" && role != "planner" {
		return proof{}, errors.New("Only a planner can report hypothesis")
	}
	if r.Verdict == "conflict" && role != "checker" {
		return proof{}, errors.New("Only a checker can report conflict")
	}
	if r.Verdict != "hypothesis" && r.Verdict != "VERIFIED" {
		return proof{}, nil
	}
	p, err := parseProof(r.Proof)
	if err != nil {
		return p, err
	}
	if r.Verdict == "hypothesis" && p.kind != "ran" {
		return p, errors.New("A hypothesis requires a ran: command")
	}
	if expected == "ran" && p.kind != "ran" {
		return p, errors.New("This step requires a ran:<command> proof")
	}
	if expected == "file" && p.kind != "file" {
		return p, errors.New("This step requires a file:line proof pointing to existing code")
	}
	if expected == "file-or-hypothesis" && p.kind != "file" && r.Verdict != "hypothesis" {
		return p, errors.New("This step requires file:line proof; if the code does not exist yet, report hypothesis and supply a ran: command")
	}
	return p, nil
}
func commandRefusal(argv []string, p Policy) string {
	if len(argv) == 0 {
		return "Empty proof command"
	}
	program := filepath.Base(argv[0])
	normalized := program
	if runtime.GOOS == "windows" {
		normalized = strings.ToLower(program)
		normalized = strings.TrimSuffix(normalized, ".exe")
		if strings.HasSuffix(normalized, ".cmd") || strings.HasSuffix(normalized, ".bat") {
			return "Proof commands cannot use batch files"
		}
	}
	if slices.Contains(p.Proof.Programs, normalized) {
		return "Proof commands cannot use " + program
	}
	// fnmatch treats path separators like ordinary characters.
	clean := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\\", "\x01"), "/", "\x02") }
	for _, pattern := range p.Proof.Patterns {
		for _, first := range []string{argv[0], normalized} {
			args := append([]string{first}, argv[1:]...)
			if ok, _ := path.Match(clean(pattern), clean(strings.Join(args, " "))); ok {
				return "Proof command matches the denylist: " + pattern
			}
		}
	}
	return ""
}
func fileRefusal(work string, p proof) (string, error) {
	base, err := filepath.EvalSymlinks(work)
	if err != nil {
		return "", err
	}
	target := p.path
	if !filepath.IsAbs(target) {
		target = filepath.Join(work, target)
	}
	target, err = filepath.EvalSymlinks(target)
	if errors.Is(err, fs.ErrNotExist) {
		return p.path + " does not exist", nil
	}
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p.path + " is outside the working directory " + work, nil
	}
	if strings.EqualFold(filepath.Ext(target), ".md") {
		return "Proof cannot point to a .md file; reference existing code", nil
	}
	info, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return p.path + " does not exist", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return p.path + " is not a regular file", nil
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return "", errors.New("The source is not UTF-8 text; check its encoding or file access policy")
	}
	n := len(textLines(string(data)))
	if p.line < 1 || p.line > n {
		return fmt.Sprintf("%s has only %d lines", p.path, n), nil
	}
	return "", nil
}

type Step struct {
	ID, Title, Description string
	Labels, Needs          []string
	Meta                   struct {
		Proof     string   `toml:"hv_proof"`
		Size      string   `toml:"hv_size"`
		Timeout   int      `toml:"hv_timeout"`
		Target    string   `toml:"hv_target"`
		CodeNeeds []string `toml:"hv_code_needs"`
		Repo      string   `toml:"hv_repo"`
		Base      string   `toml:"hv_base"`
	} `toml:"metadata"`
	Role, Persona string `toml:"-"`
	binding       Data
}
type formula struct {
	Formula string
	Vars    map[string]struct {
		Required bool
		Default  any
	}
	Steps []Step
}

func loadFormula(data []byte, filename string, vars map[string]string, validateOnly bool) (formula, error) {
	var f formula
	if err := toml.Unmarshal(data, &f); err != nil {
		return f, err
	}
	f.Formula = fallback(f.Formula, strings.SplitN(filepath.Base(filename), ".", 2)[0])
	if !safeName(f.Formula) {
		return f, errors.New("Invalid playbook name")
	}
	fill := map[string]string{}
	for k, v := range vars {
		fill[k] = v
	}
	for k, v := range f.Vars {
		if _, ok := fill[k]; !ok {
			if validateOnly {
				fill[k] = "x"
			} else if v.Required {
				return f, fmt.Errorf("Playbook %s requires --var %s=...", f.Formula, k)
			} else if v.Default != nil {
				fill[k] = str(v.Default)
			}
		}
	}
	seen := map[string]string{}
	for i := range f.Steps {
		s := &f.Steps[i]
		if s.ID == "" || seen[s.ID] != "" {
			return f, fmt.Errorf("Duplicate or empty step ID: %q", s.ID)
		}
		var extra []string
		for _, label := range s.Labels {
			switch {
			case strings.HasPrefix(label, "role:"):
				if s.Role != "" {
					return f, fmt.Errorf("Step %s can have only one role", s.ID)
				}
				s.Role = strings.TrimPrefix(label, "role:")
			case strings.HasPrefix(label, "persona:"):
				if s.Persona != "" {
					return f, fmt.Errorf("Step %s can have only one persona", s.ID)
				}
				s.Persona = strings.TrimPrefix(label, "persona:")
			default:
				extra = append(extra, label)
			}
		}
		s.Labels = extra
		if !slices.Contains(Roles, s.Role) {
			return f, fmt.Errorf("Step %s must have exactly one valid role label", s.ID)
		}
		s.Meta.Proof = fallback(s.Meta.Proof, "ran")
		if !slices.Contains(ProofTypes, s.Meta.Proof) || s.Meta.Timeout < 0 {
			return f, fmt.Errorf("Step %s has invalid proof or timeout settings", s.ID)
		}
		for _, dep := range s.Needs {
			if seen[dep] == "" {
				return f, fmt.Errorf("Step %s depends on %s, which must appear earlier", s.ID, dep)
			}
		}
		for _, dep := range s.Meta.CodeNeeds {
			if !slices.Contains(s.Needs, dep) || (seen[dep] != "worker" && seen[dep] != "owner") {
				return f, fmt.Errorf("Step %s: hv_code_needs must name worker or owner steps in needs (got %s)", s.ID, dep)
			}
		}
		if s.Meta.Target != "" && (s.Role != "checker" || !slices.Contains(s.Needs, s.Meta.Target)) {
			return f, fmt.Errorf("Step %s can use hv_target only for a checker, and the target must appear in needs", s.ID)
		}
		replace := func(token string) string {
			if v, ok := fill[templateVar.FindStringSubmatch(token)[1]]; ok {
				return v
			}
			return token
		}
		s.Title = templateVar.ReplaceAllStringFunc(fallback(s.Title, s.ID), replace)
		s.Description = templateVar.ReplaceAllStringFunc(s.Description, replace)
		s.Meta.Repo = templateVar.ReplaceAllStringFunc(s.Meta.Repo, replace)
		s.Meta.Base = templateVar.ReplaceAllStringFunc(s.Meta.Base, replace)
		seen[s.ID] = s.Role
	}
	if len(f.Steps) == 0 {
		return f, fmt.Errorf("Playbook %s has no steps", f.Formula)
	}
	return f, nil
}
func checkExpand(node, size string, f formula, p Policy) error {
	if !slices.Contains(Sizes, size) {
		return errors.New("Size must be unit, run, or program")
	}
	if (size == "unit") != (f.Formula == "slice") {
		return errors.New("A unit can only expand slice, and slice is only for units")
	}
	for _, s := range f.Steps {
		if err := checkChild(node, s.Role, p); err != nil {
			return err
		}
		if size == "program" && s.Role == "worker" {
			return errors.New("A program's children must be owners, planners, or checkers")
		}
	}
	return nil
}
func checkChild(node, role string, p Policy) error {
	d := depth(node) + 1
	if d > p.MaxDepth {
		return fmt.Errorf("Child depth %d exceeds the limit of %d", d, p.MaxDepth)
	}
	if role == "owner" && d >= p.MaxDepth {
		return fmt.Errorf("Depth %d is the last level and cannot contain an owner", d)
	}
	return nil
}
func pathsUnder(fsys fs.FS, root string) ([]string, error) {
	var paths []string
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	return paths, err
}
