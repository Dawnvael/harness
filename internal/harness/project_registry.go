package harness

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ProjectRegistry records only which local project roots to observe. It does
// not own or migrate any project ledger or change runtime project identities.
type ProjectRegistry struct{ home string }

const registrySize = 4 << 20

type RegisteredProject struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Root      string `json:"root"`
	ProjectID string `json:"project_id"`
	Mode      string `json:"mode"`
}

func OpenProjectRegistry() (ProjectRegistry, error) {
	home, err := dataHome()
	return ProjectRegistry{home}, err
}

func (r ProjectRegistry) List() ([]RegisteredProject, error) {
	f, err := os.Open(filepath.Join(r.home, "projects.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return []RegisteredProject{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if stat, err := f.Stat(); err != nil {
		return nil, err
	} else if stat.Size() > registrySize || !stat.Mode().IsRegular() {
		return nil, errors.New("Invalid project registry file")
	}
	var entries []RegisteredProject
	dec := json.NewDecoder(io.LimitReader(f, registrySize+1))
	if err := dec.Decode(&entries); err != nil {
		return nil, fmt.Errorf("Read project registry: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("Invalid trailing data in project registry")
	}
	seen := map[string]bool{}
	for _, p := range entries {
		_, err := hex.DecodeString(p.Key)
		if len(p.Key) != 32 || err != nil || p.Key != strings.ToLower(p.Key) || seen[p.Key] ||
			strings.TrimSpace(p.Name) == "" || !filepath.IsAbs(p.Root) || !mapID(p.ProjectID) ||
			p.Mode != "workspace" && p.Mode != "single-repo" {
			return nil, errors.New("Invalid or duplicate project registry entry")
		}
		seen[p.Key] = true
	}
	if entries == nil {
		entries = []RegisteredProject{}
	}
	slices.SortFunc(entries, func(a, b RegisteredProject) int {
		if n := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); n != 0 {
			return n
		}
		return strings.Compare(a.Key, b.Key)
	})
	return entries, nil
}

// Add is idempotent for the same canonical root and identity. An explicitly
// supplied name can update its display label without changing its links.
func (r ProjectRegistry) Add(root, name string) (RegisteredProject, error) {
	var err error
	if root == "" {
		root, err = detectProject()
		if err != nil {
			return RegisteredProject{}, err
		}
	}
	root, err = canonical(root)
	if err != nil {
		return RegisteredProject{}, err
	}
	meta, err := readObserverIdentity(root)
	if err != nil {
		return RegisteredProject{}, err
	}
	name = strings.TrimSpace(name)
	var entry RegisteredProject
	err = r.update(func(entries []RegisteredProject) ([]RegisteredProject, error) {
		for i, p := range entries {
			if !samePath(p.Root, root) {
				continue
			}
			if p.ProjectID != meta.ID || p.Mode != meta.Mode {
				return nil, fmt.Errorf("Project identity changed at this root; remove registry entry %s before adding it again", p.Key)
			}
			if name != "" {
				p.Name = name
				entries[i] = p
			}
			entry = p
			return entries, nil
		}
		var key [16]byte
		if _, err := rand.Read(key[:]); err != nil {
			return nil, err
		}
		entry = RegisteredProject{hex.EncodeToString(key[:]), fallback(name, filepath.Base(root)), root, meta.ID, meta.Mode}
		return append(entries, entry), nil
	})
	return entry, err
}

func (r ProjectRegistry) Remove(key string) error {
	return r.update(func(entries []RegisteredProject) ([]RegisteredProject, error) {
		i := slices.IndexFunc(entries, func(p RegisteredProject) bool { return p.Key == key })
		if i < 0 {
			return nil, errors.New("No registered project with that key; use hv project list")
		}
		return slices.Delete(entries, i, i+1), nil
	})
}

func (r ProjectRegistry) update(change func([]RegisteredProject) ([]RegisteredProject, error)) error {
	if os.Getenv("HV_BEAD") != "" {
		return errors.New("Manage the project registry from an unassigned session")
	}
	if err := os.MkdirAll(r.home, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(r.home, "projects.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		return err
	}
	defer unlockFile(lock)
	entries, err := r.List()
	if err != nil {
		return err
	}
	entries, err = change(entries)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > registrySize {
		return errors.New("Project registry is too large")
	}
	f, err := os.CreateTemp(r.home, ".projects-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(append(data, '\n'))
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(r.home, "projects.json"))
}

// Confirm the registered root and its identity before opening its data. Do not
// silently adopt a replacement root, marker, or symlink at an existing link.
func (p RegisteredProject) OpenObserver(exe string, runtime, excerpts bool) (*Observer, error) {
	root, err := canonical(p.Root)
	if err != nil || !samePath(root, p.Root) {
		return nil, ErrMapUnavailable
	}
	meta, err := readObserverIdentity(root)
	if err != nil || meta.ID != p.ProjectID || meta.Mode != p.Mode {
		return nil, ErrMapUnavailable
	}
	return newObserver(exe, root, meta, runtime, excerpts), nil
}
