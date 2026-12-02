package observerweb

import (
	"context"
	"sync"
	"time"

	"hv.local/hv/internal/harness"
)

type projectLabel struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Mode string `json:"mode"`
}

type projectSummary struct {
	projectLabel
	State      string                `json:"state"`
	ObservedAt *time.Time            `json:"observed_at,omitempty"`
	Epics      []harness.EpicSummary `json:"epics"`
}

type directoryResult struct {
	Projects []projectSummary `json:"projects"`
}

func label(p harness.RegisteredProject) projectLabel { return projectLabel{p.Key, p.Name, p.Mode} }

type catalogObserver interface {
	Queries
	Epics(context.Context) (harness.Observation[[]harness.EpicSummary], error)
}

type Directory struct {
	list func() ([]harness.RegisteredProject, error)
	open func(harness.RegisteredProject) (catalogObserver, error)
	// Bound directory scans across requests, not just within one request.
	slots     chan struct{}
	mu        sync.Mutex
	observers map[string]boundObserver
}

type boundObserver struct {
	root, id, mode string
	query          catalogObserver
}

func NewDirectory(reg harness.ProjectRegistry, exe string, runtime, excerpts bool) *Directory {
	return newDirectory(reg.List, func(p harness.RegisteredProject) (catalogObserver, error) {
		return p.OpenObserver(exe, runtime, excerpts)
	})
}

func newDirectory(list func() ([]harness.RegisteredProject, error), open func(harness.RegisteredProject) (catalogObserver, error)) *Directory {
	return &Directory{list: list, open: open, slots: make(chan struct{}, 4), observers: make(map[string]boundObserver)}
}

func (d *Directory) project(key string) (harness.RegisteredProject, error) {
	entries, err := d.list()
	if err != nil {
		return harness.RegisteredProject{}, err
	}
	for _, p := range entries {
		if p.Key == key {
			return p, nil
		}
	}
	return harness.RegisteredProject{}, harness.ErrMapNotFound
}

func (d *Directory) observer(p harness.RegisteredProject) (catalogObserver, error) {
	// Revalidate the local identity on each request before using cached queries.
	q, err := d.open(p)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if b, ok := d.observers[p.Key]; ok && b.root == p.Root && b.id == p.ProjectID && b.mode == p.Mode {
		return b.query, nil
	}
	d.observers[p.Key] = boundObserver{p.Root, p.ProjectID, p.Mode, q}
	return q, nil
}

func (d *Directory) summaries(ctx context.Context) (directoryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	entries, err := d.list()
	if err != nil {
		return directoryResult{}, err
	}
	out := directoryResult{Projects: make([]projectSummary, len(entries))}
	var workers sync.WaitGroup
	defer workers.Wait()
	for i, p := range entries {
		out.Projects[i] = projectSummary{projectLabel: label(p), State: "unavailable", Epics: []harness.EpicSummary{}}
		select {
		case d.slots <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		workers.Add(1)
		go func(i int, p harness.RegisteredProject) {
			defer workers.Done()
			defer func() { <-d.slots }()
			q, err := d.observer(p)
			if err != nil {
				return
			}
			e, err := q.Epics(ctx)
			if err != nil {
				return
			}
			out.Projects[i].Epics = e.Data
			out.Projects[i].ObservedAt = &e.Meta.ObservedAt
			out.Projects[i].State = e.Meta.Sources["beads"].State
		}(i, p)
	}
	return out, nil
}
