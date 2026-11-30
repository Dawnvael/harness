package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	collabFile      = "collaboration/manual.md"
	collabLocalFile = ".harness/" + collabFile
	collabLimit     = 64 * 1024
	collabDisabled  = "disabled: true"
)

var collabID = regexp.MustCompile(`^[a-z][a-z0-9]*([.-][a-z0-9]+)*$`)

type collabRule struct {
	ID         string `json:"id"`
	Text       string `json:"text,omitempty"`
	Disabled   bool   `json:"disabled,omitempty"`
	Path       string `json:"path"`
	Line       int    `json:"line"`
	start, end int
}

type collabManual struct {
	Path     string       `json:"path"`
	Exists   bool         `json:"exists"`
	Revision string       `json:"revision,omitempty"`
	Rules    []collabRule `json:"rules,omitempty"`
	raw      string
}

func parseCollab(raw, path string) ([]collabRule, error) {
	if len(raw) > collabLimit || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return nil, fmt.Errorf("%s: expected UTF-8 Markdown of at most %d bytes", path, collabLimit)
	}
	rules := []collabRule{}
	seen := map[string]bool{}
	var offset, bodyStart, fenceWidth int
	var fence byte
	finish := func(end int) error {
		if len(rules) == 0 {
			return nil
		}
		r := &rules[len(rules)-1]
		r.end = end
		r.Text = strings.TrimSpace(raw[bodyStart:end])
		if r.Text == "" {
			return fmt.Errorf("%s:%d: %s has no content (use %q to suppress inheritance)", path, r.Line, r.ID, collabDisabled)
		}
		if r.Text == collabDisabled {
			r.Disabled, r.Text = true, ""
		}
		return nil
	}
	for i, part := range strings.SplitAfter(raw, "\n") {
		start := offset
		offset += len(part)
		line := strings.TrimRight(part, "\r\n")
		if i == 0 {
			line = strings.TrimPrefix(line, string(rune(0xFEFF)))
		}
		trim := strings.TrimLeft(line, " ")
		if len(line)-len(trim) <= 3 && len(trim) > 0 && (trim[0] == '`' || trim[0] == '~') {
			width := 1
			for width < len(trim) && trim[width] == trim[0] {
				width++
			}
			if len(rules) > 0 && width >= 3 && fence == 0 {
				fence, fenceWidth = trim[0], width
				continue
			}
			if fence == trim[0] && width >= fenceWidth && strings.TrimSpace(trim[width:]) == "" {
				fence = 0
				continue
			}
		}
		if fence != 0 {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			id := strings.TrimSpace(line[3:])
			if !collabID.MatchString(id) || seen[id] {
				return nil, fmt.Errorf("%s:%d: invalid or duplicate rule ID %q", path, i+1, id)
			}
			if err := finish(start); err != nil {
				return nil, err
			}
			rules = append(rules, collabRule{ID: id, Path: path, Line: i + 1, start: start})
			seen[id], bodyStart = true, offset
		} else if len(rules) == 0 && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "# ") {
			return nil, fmt.Errorf("%s:%d: expected a rule heading like '## architecture.order'", path, i+1)
		}
	}
	if fence != 0 {
		return nil, fmt.Errorf("%s: unclosed code fence", path)
	}
	return rules, finish(len(raw))
}

func mergeCollab(global, local []collabRule) (rules, suppressed []collabRule) {
	records := map[string]collabRule{}
	order := []string{}
	for _, layer := range [][]collabRule{global, local} {
		for _, rule := range layer {
			if _, ok := records[rule.ID]; !ok {
				order = append(order, rule.ID)
			}
			records[rule.ID] = rule
		}
	}
	rules, suppressed = []collabRule{}, []collabRule{}
	for _, id := range order {
		rule := records[id]
		if rule.Disabled {
			suppressed = append(suppressed, rule)
		} else {
			rules = append(rules, rule)
		}
	}
	return rules, suppressed
}

// Check each relative component; repository symlinks must not redirect personal data.
func collabPath(base, rel string, createParents bool) (string, error) {
	path := base
	parts := strings.Split(rel, "/")
	for i, name := range parts {
		path = filepath.Join(path, name)
		st, err := os.Lstat(path)
		last := i == len(parts)-1
		if errors.Is(err, os.ErrNotExist) {
			if createParents && !last {
				if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
					return "", err
				}
				st, err = os.Lstat(path)
			} else {
				continue
			}
		}
		if err != nil {
			return "", err
		}
		if !last && !st.IsDir() || last && !st.Mode().IsRegular() {
			return "", fmt.Errorf("%s: expected a %s, not a link or special file", path, map[bool]string{true: "regular file", false: "directory"}[last])
		}
	}
	return path, nil
}

func readCollabInput(path string) (string, error) {
	r := os.Stdin
	if path != "-" {
		var err error
		r, err = os.Open(path)
		if err != nil {
			return "", err
		}
		defer r.Close()
	}
	b, err := io.ReadAll(io.LimitReader(r, collabLimit+1))
	if err == nil && len(b) > collabLimit {
		err = fmt.Errorf("%s: input exceeds %d bytes", path, collabLimit)
	}
	return string(b), err
}

func loadCollab(path string) (collabManual, error) {
	m := collabManual{Path: path, Rules: []collabRule{}}
	raw, err := readCollabInput(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	m.Rules, err = parseCollab(raw, path)
	if err != nil {
		return m, err
	}
	sum := sha256.Sum256([]byte(path + "\x00" + raw))
	m.Exists, m.Revision, m.raw = true, hex.EncodeToString(sum[:]), raw
	return m, nil
}

type collabScope struct {
	cwd, userBase string
	// Inclusive search path in nearest-first order. Nothing outside it is read.
	dirs []string
}

func currentCollabScope() (collabScope, error) {
	var s collabScope
	cwd, err := os.Getwd()
	if err != nil {
		return s, err
	}
	s.cwd, err = canonical(cwd)
	if err != nil {
		return s, err
	}
	s.userBase, err = dataHome()
	if err != nil {
		return s, err
	}
	// A workspace can contain more than one Git root. Otherwise the nearest Git
	// root bounds lookup. For ordinary folders, search no higher than home (if
	// inside it), and never treat the filesystem root itself as a profile.
	home, _ := os.UserHomeDir()
	if home != "" {
		home, _ = canonical(home)
	}
	gitEnd := 0
	for here := s.cwd; ; here = filepath.Dir(here) {
		s.dirs = append(s.dirs, here)
		if st, err := os.Lstat(filepath.Join(here, filepath.FromSlash(workspaceFile))); err == nil && st.Mode().IsRegular() {
			return s, nil
		}
		if gitEnd == 0 && collabGitMarker(here) {
			gitEnd = len(s.dirs)
		}
		up := filepath.Dir(here)
		if samePath(here, home) || up == here || filepath.Dir(up) == up {
			break
		}
	}
	if gitEnd > 0 {
		s.dirs = s.dirs[:gitEnd]
	}
	return s, nil
}

func collabGitMarker(dir string) bool {
	st, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && (st.IsDir() || st.Mode().IsRegular())
}

func localCollabPath(dir string, create bool) (string, error) {
	p, err := collabPath(dir, collabLocalFile, create)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(p); !create && errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	for a := dir; ; a = filepath.Dir(a) {
		if collabGitMarker(a) {
			tracked, err := git(dir, "--literal-pathspecs", "ls-files", "--", collabLocalFile)
			if err != nil {
				return "", err
			}
			if tracked != "" {
				return "", fmt.Errorf("%s: personal manuals must not be tracked by Git", p)
			}
			if create {
				if _, err := git(dir, "check-ignore", "-q", "--", collabLocalFile); err != nil {
					ignore, err := collabPath(dir, ".harness/collaboration/.gitignore", false)
					if err != nil {
						return "", err
					}
					if err := createCollabFile(ignore, "*\n"); err != nil && !errors.Is(err, os.ErrExist) {
						return "", err
					}
					if _, err := git(dir, "check-ignore", "-q", "--", collabLocalFile); err != nil {
						return "", fmt.Errorf("%s: Git does not ignore this path; add a local ignore before proceeding", p)
					}
				}
			}
			break
		}
		if filepath.Dir(a) == a {
			break
		}
	}
	return p, nil
}

func (s collabScope) nearest() (collabManual, string, error) {
	for _, dir := range s.dirs {
		path, err := localCollabPath(dir, false)
		if err != nil {
			return collabManual{}, "", err
		}
		m, err := loadCollab(path)
		if err != nil || m.Exists {
			return m, dir, err
		}
	}
	return collabManual{Rules: []collabRule{}}, "", nil
}

func (s collabScope) global(create bool) (string, error) {
	if create {
		if err := os.MkdirAll(s.userBase, 0700); err != nil {
			return "", err
		}
	}
	return collabPath(s.userBase, collabFile, create)
}

func (e *Engine) collaborationScope() (collabScope, error) {
	if e.actor != "" {
		return collabScope{}, errors.New("Personal collaboration manuals are for the user-facing session, not assigned nodes")
	}
	return currentCollabScope()
}

func (e *Engine) CollabShow(details bool) error {
	s, err := e.collaborationScope()
	if err != nil {
		return err
	}
	globalPath, err := s.global(false)
	if err != nil {
		return err
	}
	global, err := loadCollab(globalPath)
	if err != nil {
		return err
	}
	local, _, err := s.nearest()
	if err != nil {
		return err
	}
	effective, suppressed := mergeCollab(global.Rules, local.Rules)
	if !details {
		global.Rules, local.Rules = nil, nil
	}
	return e.say(Data{"cwd": s.cwd, "here": filepath.Join(s.cwd, filepath.FromSlash(collabLocalFile)), "global": global, "local": local, "effective": effective, "suppressed": suppressed})
}

func (e *Engine) CollabInit(global bool, input string) error {
	s, err := e.collaborationScope()
	if err != nil {
		return err
	}
	raw, err := readCollabInput(input)
	if err != nil {
		return err
	}
	rules, err := parseCollab(raw, input)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return errors.New("An initial collaboration manual needs at least one rule")
	}
	var path string
	if global {
		path, err = s.global(true)
	} else {
		path, err = localCollabPath(s.cwd, true)
	}
	if err != nil {
		return err
	}
	if err := createCollabFile(path, raw); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists; use collaboration maintenance instead", path)
		}
		return err
	}
	return e.say(Data{"created": path, "rules": len(rules)})
}

func createCollabFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

func replaceCollabFile(path, text string, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".collab-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(mode.Perm()); err != nil {
		_ = f.Close()
		return err
	}
	_, err = f.WriteString(text)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func collabEditText(m collabManual, id, op, body string) (string, error) {
	if !collabID.MatchString(id) {
		return "", errors.New("Invalid collaboration rule ID")
	}
	i := slices.IndexFunc(m.Rules, func(r collabRule) bool { return r.ID == id })
	if op == "remove" {
		if i < 0 {
			return "", fmt.Errorf("%s has no rule %s", m.Path, id)
		}
		return m.raw[:m.Rules[i].start] + m.raw[m.Rules[i].end:], nil
	}
	if op == "disable" {
		body = collabDisabled
	} else if op != "set" || strings.TrimSpace(body) == collabDisabled {
		return "", errors.New("Use the disable operation to suppress a rule")
	}
	newline := "\n"
	if strings.Contains(m.raw, "\r\n") {
		newline = "\r\n"
	}
	body = strings.ReplaceAll(strings.TrimSpace(body), "\r\n", "\n")
	body = strings.ReplaceAll(body, "\n", newline)
	entry := "## " + id + newline + body + newline
	parsed, err := parseCollab(entry, m.Path)
	if err != nil {
		return "", err
	}
	if len(parsed) != 1 {
		return "", errors.New("Edit one rule at a time; its body cannot contain another rule heading")
	}
	if i >= 0 {
		return m.raw[:m.Rules[i].start] + entry + newline + m.raw[m.Rules[i].end:], nil
	}
	sep := ""
	if m.raw != "" && !strings.HasSuffix(m.raw, newline+newline) {
		sep = newline
		if !strings.HasSuffix(m.raw, newline) {
			sep += newline
		}
	}
	return m.raw + sep + entry, nil
}

func (e *Engine) CollabEdit(id, scope, revision, op, input string) error {
	s, err := e.collaborationScope()
	if err != nil {
		return err
	}
	if (op == "set") != (input != "") {
		return errors.New("Provide --file for set only (use '-' for standard input)")
	}
	var m collabManual
	var owner string
	switch scope {
	case "global":
		var path string
		path, err = s.global(false)
		if err == nil {
			m, err = loadCollab(path)
		}
	case "local":
		m, owner, err = s.nearest()
	default:
		return errors.New("Scope must be global or local")
	}
	if err != nil {
		return err
	}
	if !m.Exists || revision == "" {
		return errors.New("Initialize the scope first and use the revision from 'hv collab show'")
	}
	if m.Revision != revision {
		return errors.New("The manual or its scope changed; reload and review before editing")
	}
	path := m.Path
	body := ""
	if input != "" {
		body, err = readCollabInput(input)
		if err != nil {
			return err
		}
	}
	lockPath, err := collabPath(filepath.Dir(path), ".edit.lock", false)
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		return err
	}
	defer unlockFile(lock)
	if scope == "local" {
		m, _, err = s.nearest()
	} else {
		m, err = loadCollab(path)
	}
	if err != nil {
		return err
	}
	if !m.Exists || m.Revision != revision || !samePath(m.Path, path) {
		return errors.New("The manual or its scope changed; reload and review before editing")
	}
	updated, err := collabEditText(m, id, op, body)
	if err != nil {
		return err
	}
	if _, err := parseCollab(updated, path); err != nil {
		return err
	}
	if scope == "local" {
		// A manual can have been created by hand or before the directory became a repo.
		if _, err := localCollabPath(owner, true); err != nil {
			return err
		}
	}
	if err := replaceCollabFile(path, updated, 0600); err != nil {
		return err
	}
	return e.say(Data{"updated": path, "rule": id, "operation": op})
}
