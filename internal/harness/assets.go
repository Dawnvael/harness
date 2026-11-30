package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	hv "hv.local/hv"
)

type resources struct{ override string }

func (r resources) files() fs.FS {
	if r.override != "" {
		return os.DirFS(r.override)
	}
	return hv.Assets
}
func (r resources) read(p string) ([]byte, error) { return fs.ReadFile(r.files(), p) }
func dataHome() (string, error) {
	if s := os.Getenv("HV_DATA_HOME"); s != "" {
		return filepath.Abs(s)
	}
	p, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(p, "hv"), nil
}
func digest(raw []byte) string { v := sha256.Sum256(raw); return hex.EncodeToString(v[:])[:12] }

// Materialize the plugin because agent hosts consume real paths rather than a Go FS.
// An installation-specific generation is immutable to callers and published atomically.
func (r resources) plugin() (string, error) {
	if r.override != "" {
		return filepath.Join(r.override, ".agents"), nil
	}
	h, err := dataHome()
	if err != nil {
		return "", err
	}
	cache := filepath.Join(h, "embedded")
	paths, err := pathsUnder(hv.Assets, ".agents")
	if err != nil {
		return "", err
	}
	paths = append(paths, "rules/standing.md")
	hash := sha256.New()
	for _, p := range paths {
		b, err := r.read(p)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "%s\x00%d\x00", p, len(b))
		hash.Write(b)
	}
	dest := filepath.Join(cache, hex.EncodeToString(hash.Sum(nil))[:20])
	plugin := filepath.Join(dest, ".agents")
	if directory(dest) {
		return plugin, nil
	}
	if err = os.MkdirAll(cache, 0755); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(cache, ".hv-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	for _, p := range paths {
		raw, err := r.read(p)
		if err != nil {
			return "", err
		}
		dest := filepath.Join(staging, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, raw, 0644); err != nil {
			return "", err
		}
	}
	if err = os.Rename(staging, dest); err != nil && !directory(dest) {
		return "", err
	}
	return plugin, nil
}
func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return h, nil
		}
		return filepath.Join(h, p[2:]), nil
	}
	return filepath.Abs(p)
}

// InstallSkills exports real directories (no Windows symlink privilege needed).
// Never overwrite another installation or user edits; a conflict is listed in the result.
func (e *Engine) InstallSkills(target string, all, link, remove, enableCollab bool) error {
	target, err := expandHome(target)
	if err != nil {
		return err
	}
	if enableCollab && (e.actor != "" || filepath.Base(target) != "skills") {
		return errors.New("--enable-collab requires the Claude Code user skills directory and a user-facing session")
	}
	if !remove {
		if err = os.MkdirAll(target, 0755); err != nil {
			return err
		}
	}
	entries, err := fs.ReadDir(e.resources.files(), ".agents/skills")
	if err != nil {
		return err
	}
	var plugin string
	if link {
		plugin, err = e.resources.plugin()
		if err != nil {
			return err
		}
	}
	result := []Data{}
	for _, d := range entries {
		name := d.Name()
		if !d.IsDir() || !all && !strings.HasPrefix(name, "hv-") {
			continue
		}
		p := filepath.Join(target, name)
		row := Data{"skill": name}
		result = append(result, row)
		raw, err := e.resources.read(".agents/skills/" + name + "/SKILL.md")
		if err != nil {
			return err
		}
		if link {
			source := filepath.Join(plugin, "skills", name)
			destPath, pathErr := filepath.EvalSymlinks(p)
			sourcePath, _ := filepath.EvalSymlinks(source)
			info, statErr := os.Lstat(p)
			if statErr == nil && info.Mode()&os.ModeSymlink != 0 && pathErr == nil && destPath == sourcePath {
				if remove {
					if err := os.Remove(p); err != nil {
						return err
					}
					row["status"] = "removed"
				} else {
					row["status"] = "already linked"
				}
				continue
			}
			if statErr == nil {
				row["status"] = "skipped: something else is there"
				row["path"] = p
				continue
			}
			if !errors.Is(statErr, os.ErrNotExist) {
				return statErr
			}
			if remove {
				row["status"] = "not linked"
				continue
			}
			if err = os.Symlink(source, p); err != nil {
				return fmt.Errorf("Link %s: %w (use hv install-skills to copy instead)", p, err)
			}
			row["status"] = "linked"
			continue
		}
		if err := os.Mkdir(p, 0755); err != nil {
			if !errors.Is(err, os.ErrExist) {
				return err
			}
			existing, readErr := os.ReadFile(filepath.Join(p, "SKILL.md"))
			if readErr == nil && string(raw) == string(existing) {
				row["status"] = "already installed"
			} else {
				row["status"] = "skipped: existing skill differs"
				row["path"] = p
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(p, "SKILL.md"), raw, 0644); err != nil {
			_ = os.Remove(p)
			return err
		}
		row["status"] = "installed"
	}
	// pstack principles are MIT; include the notice with copies as well as the plugin.
	if !link && all {
		license, err := e.resources.read(".agents/LICENSE-pstack")
		if err != nil {
			return err
		}
		p := filepath.Join(target, "LICENSE-hv-pstack")
		out, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			_, err = out.Write(license)
			err = errors.Join(err, out.Close())
		}
		if err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	if enableCollab {
		for _, name := range []string{"collab-init", "collab", "collab-maintain"} {
			if !slices.ContainsFunc(result, func(row Data) bool {
				return row["skill"] == name && (row["status"] == "installed" || row["status"] == "already installed")
			}) {
				return fmt.Errorf("Cannot enable collaboration: %s is missing or a different copy is already installed", name)
			}
		}
		row, err := enableCollaboration(filepath.Dir(target))
		if err != nil {
			return err
		}
		result = append(result, row)
	}
	return e.say(result)
}

const collabStart = "<!-- hv:collab:start -->"
const collabEnd = "<!-- hv:collab:end -->"
const collabActivation = collabStart + "\n" +
	"## Personal collaboration\n\n" +
	"In a user-facing session (not an assigned `HV_BEAD` node), load the `collab` skill before starting work with the user, even outside Harness workflows. Reload when the working scope changes or the manual is updated. If the skill or `hv` is unavailable, continue normally. The manual describes preferences, not permissions.\n" + collabEnd

func enableCollaboration(configDir string) (Data, error) {
	path, err := collabPath(configDir, "CLAUDE.md", false)
	if err != nil {
		return nil, err
	}
	row := Data{"feature": "personal collaboration", "path": path, "status": "enabled"}
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return row, createCollabFile(path, collabActivation+"\n")
	}
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if strings.Contains(text, collabStart) || strings.Contains(text, collabEnd) {
		if !strings.Contains(text, collabActivation) || strings.Count(text, collabStart) != 1 || strings.Count(text, collabEnd) != 1 {
			return nil, fmt.Errorf("%s: existing collaboration instructions differ; review the marked block yourself", path)
		}
		row["status"] = "already enabled"
		return row, nil
	}
	sep := ""
	if len(raw) > 0 {
		sep = "\n"
		if !strings.HasSuffix(text, "\n") {
			sep += "\n"
		}
	}
	addition := sep + collabActivation + "\n"
	if strings.Contains(string(raw), "\r\n") {
		addition = strings.ReplaceAll(addition, "\n", "\r\n")
	}
	latest, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if string(latest) != string(raw) {
		return nil, fmt.Errorf("%s changed during installation; rerun after reviewing it", path)
	}
	return row, replaceCollabFile(path, string(raw)+addition, st.Mode())
}

type launchConfig struct {
	Tool, Model string
	Mode        string   `toml:"permission_mode"`
	Tools       []string `toml:"extra_disallowed_tools"`
}
type roleConfig struct {
	Description string
	Writes      bool
	Principles  []string
	Launch      launchConfig
}
type persona struct {
	Name, Layer, Source, Digest string `toml:"-"`
	Kind, Description, Prompt   string
	Principles                  []string
	Launch                      launchConfig
}

var permissionOrder = []string{"bypassPermissions", "auto", "acceptEdits", "dontAsk", "manual", "plan"}

func (r resources) role(name string) (roleConfig, error) {
	var out roleConfig
	if !slices.Contains(Roles, name) {
		return out, fmt.Errorf("Role %s not found", name)
	}
	raw, err := r.read("roles/" + name + ".toml")
	if err != nil {
		return out, err
	}
	err = toml.Unmarshal(raw, &out)
	return out, err
}
func (r resources) parsePersona(name, layer, source string, raw []byte) (persona, error) {
	p := persona{Name: name, Layer: layer, Source: source, Digest: digest(raw)}
	if err := toml.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	where := fmt.Sprintf("Persona %s (%s)", name, source)
	role, err := r.role(p.Kind)
	if err != nil {
		return p, fmt.Errorf("%s must specify a valid kind: %w", where, err)
	}
	if strings.TrimSpace(p.Prompt) == "" {
		return p, fmt.Errorf("%s is missing a prompt", where)
	}
	for _, n := range p.Principles {
		if !safeName(n) {
			return p, fmt.Errorf("Invalid principle: %s", n)
		}
		if _, err := r.read(".agents/skills/principle-" + n + "/SKILL.md"); err != nil {
			return p, fmt.Errorf("%s references unknown principle %s", where, n)
		}
	}
	if p.Launch.Tool != "" && p.Launch.Tool != "claude" && p.Launch.Tool != "fake" {
		return p, fmt.Errorf("The tool for %s must be claude or fake", where)
	}
	if v := p.Launch.Mode; v != "" {
		i := slices.Index(permissionOrder, v)
		if i < 0 {
			return p, fmt.Errorf("%s specifies unknown permission_mode %s", where, v)
		}
		if i < slices.Index(permissionOrder, fallback(role.Launch.Mode, "bypassPermissions")) {
			return p, fmt.Errorf("%s relaxes permissions to %s; personas can only tighten them", where, v)
		}
	}
	var controls map[string]any
	if err := toml.Unmarshal(raw, &controls); err != nil {
		return p, err
	}
	launch, _ := controls["launch"].(map[string]any)
	for _, k := range []string{"writes", "disallowed_tools"} {
		_, atTop := controls[k]
		_, inLaunch := launch[k]
		if atTop || inLaunch {
			return p, fmt.Errorf("%s cannot set %s; personas may only add restrictions with extra_disallowed_tools", where, k)
		}
	}
	return p, nil
}
func (p persona) apply(c roleConfig) roleConfig {
	c.Principles = unique(c.Principles, p.Principles...)
	c.Launch.Tools = unique(c.Launch.Tools, p.Launch.Tools...)
	c.Launch.Tool = fallback(p.Launch.Tool, c.Launch.Tool)
	c.Launch.Model = fallback(p.Launch.Model, c.Launch.Model)
	c.Launch.Mode = fallback(p.Launch.Mode, c.Launch.Mode)
	return c
}
func unique(base []string, extra ...string) []string {
	res := slices.Clone(base)
	for _, s := range extra {
		if !slices.Contains(res, s) {
			res = append(res, s)
		}
	}
	return res
}

type library struct {
	layer, dir string
	fs         fs.FS
}

func (l library) source(name string) string {
	if l.dir != "" {
		return filepath.Join(l.dir, name)
	}
	return "embedded:personas/" + name
}
func (e *Engine) globalLibrary(kind string) (string, error) {
	if e.resources.override != "" {
		return filepath.Join(e.resources.override, kind), nil
	}
	d, err := dataHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, kind), nil
}
func (e *Engine) libraries(need string) ([]library, error) {
	var out []library
	add := func(layer, p string) { out = append(out, library{layer, p, os.DirFS(p)}) }
	if need != "" {
		if !safeID(need) {
			return nil, fmt.Errorf("Invalid node ID: %q", need)
		}
		add("need", filepath.Join(e.home(need), "team", "personas"))
	}
	add("project", filepath.Join(e.state, "personas"))
	global, err := e.globalLibrary("personas")
	if err != nil {
		return nil, err
	}
	add("global", global)
	if e.resources.override == "" {
		f, err := fs.Sub(hv.Assets, "personas")
		if err != nil {
			return nil, err
		}
		out = append(out, library{"global", "", f})
	}
	return out, nil
}
func (e *Engine) personaFor(need, name, kind, step string) (persona, error) {
	if name == "" {
		return persona{}, nil
	}
	if !safeName(name) {
		return persona{}, fmt.Errorf("Invalid persona: %s", name)
	}
	layers, err := e.libraries(need)
	if err != nil {
		return persona{}, err
	}
	file := name + ".toml"
	for _, l := range layers {
		raw, err := fs.ReadFile(l.fs, file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return persona{}, err
		}
		p, err := e.resources.parsePersona(name, l.layer, l.source(file), raw)
		if err != nil {
			return p, err
		}
		if p.Kind != kind {
			return p, fmt.Errorf("Step %s has role %s, but persona %s has role %s; a persona cannot change the role", step, kind, name, p.Kind)
		}
		return p, nil
	}
	return persona{}, fmt.Errorf("Persona %s not found (searched Epic, project, and global libraries)", name)
}
func (e *Engine) Personas(need string) error {
	layers, err := e.libraries(need)
	if err != nil {
		return err
	}
	rows := []Data{}
	seen := map[string]bool{}
	for _, l := range layers {
		entries, err := fs.ReadDir(l.fs, ".")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, d := range entries {
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".toml") {
				continue
			}
			name := strings.TrimSuffix(d.Name(), ".toml")
			row := Data{"name": name, "layer": l.layer, "path": l.source(d.Name()), "shadowed": seen[name]}
			seen[name] = true
			b, err := fs.ReadFile(l.fs, d.Name())
			if err != nil {
				return err
			}
			p, err := e.resources.parsePersona(name, l.layer, l.source(d.Name()), b)
			if err != nil {
				row["error"] = err.Error()
			} else {
				row["kind"] = p.Kind
				row["description"] = p.Description
			}
			rows = append(rows, row)
		}
	}
	return e.say(rows)
}

func CheckResourceOverride(root string) error {
	r := resources{root}
	for _, name := range []string{"config/policy.toml", ".agents/.claude-plugin/plugin.json", "rules/standing.md"} {
		if _, err := r.read(name); err != nil {
			return fmt.Errorf("HV_ROOT resources are incomplete: %w", err)
		}
	}
	return nil
}
