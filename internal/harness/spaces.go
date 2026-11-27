package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A binding belongs to a project (the file), a Beads Epic, and a persistent
// core identity. It survives core restarts, but does not follow a different core.
type spaceBindings map[string]map[string]string // Epic -> core ID -> Space ID

func (e *Engine) spaceBindings() (spaceBindings, error) {
	var bindings spaceBindings
	err := readJSON(filepath.Join(e.state, "spaces.json"), &bindings)
	if errors.Is(err, fs.ErrNotExist) {
		return make(spaceBindings), nil
	}
	if err != nil {
		return nil, fmt.Errorf("Read Space bindings: %w", err)
	}
	if bindings == nil {
		return nil, errors.New("Invalid Space bindings file")
	}
	return bindings, nil
}

// Space lookup is read-only and uses the same hc instance as terminal.launch.
// Herdr App stores its local layout in the herdr-app core document. Read only
// Space IDs; layout, tabs and terminal lifetime still belong to Herdr.
func (h sessionRuntime) spaceSnapshot() (coreSpaces, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.bin, "connect", "--json")
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"server.status"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"doc.get","params":{"name":"herdr-app"}}` + "\n")
	out := &limitedBuffer{max: 4 << 20}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return coreSpaces{}, fmt.Errorf("Query Spaces on the current hc instance: %w", err)
	}
	return decodeCoreSpaces(out)
}

type coreSpaces struct {
	ID     string
	Spaces []string
}

func decodeCoreSpaces(r io.Reader) (coreSpaces, error) {
	var snapshot coreSpaces
	var gotLayout bool
	d := json.NewDecoder(r)
	for {
		var reply struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if err := d.Decode(&reply); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return coreSpaces{}, fmt.Errorf("Cannot read the hc Space response: %w", err)
		}
		switch reply.ID {
		case 1:
			var status struct {
				Core struct{ ID string } `json:"core"`
			}
			if err := json.Unmarshal(reply.Result, &status); err != nil || status.Core.ID == "" {
				return coreSpaces{}, errors.New("hc did not return a valid core ID")
			}
			snapshot.ID = status.Core.ID
		case 2:
			var doc struct {
				Value json.RawMessage `json:"value"`
			}
			var layout struct {
				Spaces []struct{ ID string } `json:"spaces"`
			}
			if err := json.Unmarshal(reply.Result, &doc); err != nil || json.Unmarshal(doc.Value, &layout) != nil {
				return coreSpaces{}, errors.New("hc did not return a valid Herdr layout")
			}
			gotLayout = true
			for _, space := range layout.Spaces {
				snapshot.Spaces = append(snapshot.Spaces, space.ID)
			}
		}
	}
	if snapshot.ID == "" || !gotLayout {
		return coreSpaces{}, errors.New("The hc Space response is incomplete")
	}
	return snapshot, nil
}

// SetSpace binds an existing local Space, or removes the binding when space is
// empty. It never modifies Herdr's layout or touches existing terminals.
func (e *Engine) SetSpace(need, space string) error {
	if e.actor != "" {
		return errors.New("Only a human can change an Epic's Space binding")
	}
	if !safeID(need) || parent(need) != "" {
		return errors.New("A Space can only be bound to a root Epic")
	}
	return e.lock(func() error {
		i, err := e.ledger.show(need)
		if err != nil {
			return err
		}
		if i.ID != need || !i.has("hv:need") || !i.has("hv:node") {
			return fmt.Errorf("%s is not an hv Epic", need)
		}
		bindings, err := e.spaceBindings()
		if err != nil {
			return err
		}
		snapshot, err := e.hc.spaceSnapshot()
		if err != nil {
			return err
		}
		if space != "" {
			if !slices.Contains(snapshot.Spaces, space) {
				return fmt.Errorf("The current hc instance has no Space %q; use herdr-app ls to check the Space ID and core instance", space)
			}
			for other, byCore := range bindings {
				if other != need && byCore[snapshot.ID] == space {
					return fmt.Errorf("Space %q is already bound to Epic %s", space, other)
				}
			}
		}
		if bindings[need][snapshot.ID] != space {
			if space == "" {
				delete(bindings[need], snapshot.ID)
				if len(bindings[need]) == 0 {
					delete(bindings, need)
				}
			} else {
				if bindings[need] == nil {
					bindings[need] = make(map[string]string)
				}
				bindings[need][snapshot.ID] = space
			}
			if err := e.saveSpaceBindings(bindings); err != nil {
				return err
			}
		}
		return e.say(Data{"need": need, "space_id": space})
	})
}

func (e *Engine) saveSpaceBindings(bindings spaceBindings) error {
	f, err := os.CreateTemp(e.state, ".spaces-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(bindings)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(e.state, "spaces.json"))
}

func (e *Engine) spaceForSpawn(need string) (string, error) {
	bindings, err := e.spaceBindings()
	if err != nil || len(bindings[need]) == 0 {
		return "", err
	}
	snapshot, err := e.hc.spaceSnapshot()
	if err != nil {
		return "", err
	}
	space := bindings[need][snapshot.ID]
	if space != "" && !slices.Contains(snapshot.Spaces, space) {
		return "", fmt.Errorf("The bound Space %q no longer exists; you can rebind it", space)
	}
	return space, nil
}
