package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestProjectRegistryKeepsIndependentStableKeys(t *testing.T) {
	t.Setenv("HV_DATA_HOME", t.TempDir())
	t.Setenv("HV_BEAD", "")
	reg, err := OpenProjectRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if projects, err := reg.List(); err != nil || len(projects) != 0 {
		t.Fatalf("empty registry: %+v %v", projects, err)
	}
	// Real projects can have the same saved hv ID: the registry key, not that
	// ID or the display name, distinguishes two ledgers in the directory.
	root := t.TempDir()
	roots := []string{filepath.Join(root, "A"), filepath.Join(root, "B")}
	for _, p := range roots {
		if err := os.MkdirAll(filepath.Join(p, ".harness"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, ".harness", "project.json"), []byte(`{"id":"same-id","mode":"single-repo"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for _, root := range roots {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			if _, err := reg.Add(p, "Same name"); err != nil {
				t.Error(err)
			}
		}(root)
	}
	wg.Wait()
	projects, err := reg.List()
	if err != nil || len(projects) != 2 || projects[0].Key == projects[1].Key {
		t.Fatalf("expected independent registrations: %+v %v", projects, err)
	}
	original := projects[0]
	renamed, err := reg.Add(original.Root, "Renamed")
	if err != nil || renamed.Key != original.Key || renamed.Name != "Renamed" {
		t.Fatalf("display name update should leave links intact: %+v %v", renamed, err)
	}
	marker := filepath.Join(original.Root, ".harness", "project.json")
	if err := os.WriteFile(marker, []byte(`{"id":"replacement"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := original.OpenObserver("hv", false, false); !errors.Is(err, ErrMapUnavailable) {
		t.Fatalf("a replaced project cannot inherit the old link: %v", err)
	}
	if err := reg.Remove(original.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("removing a registration touched the project: %v", err)
	}
	projects, err = reg.List()
	if err != nil || len(projects) != 1 || projects[0].Key == original.Key {
		t.Fatalf("only the chosen registration should be removed: %+v %v", projects, err)
	}
}

func TestDirectoryEpicsIncludeClosedWorkWithoutReadingDecisions(t *testing.T) {
	o := &Observer{ledger: needsOnly{items: []issue{
		{ID: "p-b", Title: "Epic B", Status: "closed", Labels: []string{"hv:need", "hv:node"}},
		{ID: "p-a", Title: "Epic A", Status: "open", Labels: []string{"hv:need", "hv:node"}, Meta: Data{"hv_frame_need": "Feature goal"}},
		{ID: "p-a.1", Title: "Child", Status: "open", Labels: []string{"hv:node"}},
	}}}
	result, err := o.Epics(context.Background())
	if err != nil || len(result.Data) != 2 {
		t.Fatalf("expected both Epics: %+v %v", result, err)
	}
	if result.Data[0].ID != "p-a" || result.Data[0].Need != "Feature goal" || result.Data[1].ID != "p-b" || result.Data[1].Status != "closed" {
		t.Fatalf("unexpected Epic summaries: %+v", result.Data)
	}
}

type needsOnly struct {
	mapLedger // Any attempt to read beyond the overview's needs will fail the test.
	items     []issue
}

func (b needsOnly) needs(context.Context) ([]issue, error) { return b.items, nil }
