package observerweb

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"hv.local/hv/internal/harness"
)

type directoryStub struct {
	Queries
	epic harness.EpicSummary
}

func (s directoryStub) Epics(context.Context) (harness.Observation[[]harness.EpicSummary], error) {
	return harness.Observation[[]harness.EpicSummary]{Data: []harness.EpicSummary{s.epic}, Meta: harness.ObservationMeta{
		Sources: map[string]harness.ObservationSource{"beads": {State: "fresh"}},
	}}, nil
}

func (s directoryStub) Evidence(_ context.Context, need, node, key string) (harness.Observation[harness.MapEvidence], error) {
	if need != s.epic.ID || node != need+".1" || key != "proof-log" {
		return harness.Observation[harness.MapEvidence]{}, harness.ErrMapNotFound
	}
	return harness.Observation[harness.MapEvidence]{Data: harness.MapEvidence{
		NodeID:  node,
		Excerpt: harness.MapExcerpt{State: "available", Text: s.epic.Title},
	}}, nil
}

func TestGlobalDirectoryScopesIdenticalEpicAndEvidenceIDs(t *testing.T) {
	const host = "127.0.0.1:7781"
	const token = "directory-tests-local-only"
	entries := []harness.RegisteredProject{
		{Key: "alpha", Name: "Alpha", ProjectID: "shared", Root: "/private/alpha", Mode: "single-repo"},
		{Key: "beta", Name: "Beta", ProjectID: "shared", Root: "/private/beta", Mode: "workspace"},
		{Key: "offline", Name: "Offline", Root: "/private/offline", Mode: "workspace"},
	}
	d := newDirectory(func() ([]harness.RegisteredProject, error) { return entries, nil }, func(p harness.RegisteredProject) (catalogObserver, error) {
		switch p.Key {
		case "alpha":
			return directoryStub{epic: harness.EpicSummary{ID: "same-id", Title: "Alpha proof", Status: "open"}}, nil
		case "beta":
			return directoryStub{epic: harness.EpicSummary{ID: "same-id", Title: "Beta proof", Status: "closed"}}, nil
		default:
			return nil, harness.ErrMapUnavailable
		}
	})
	h := handler(nil, d, host, token)
	request := func(method, path string, authenticated bool, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+host+path, nil)
		if authenticated {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, code, w.Body.String())
		}
		if body := w.Body.String(); strings.Contains(body, "/private/") || strings.Contains(body, token) {
			t.Fatalf("response leaked local data: %s", body)
		}
		return w.Body.String()
	}
	request("GET", "/api/v1/projects", false, 401)
	request("POST", "/api/v1/projects", true, 405)
	request("GET", "/api/v1/needs/same-id", true, 404)
	request("GET", "/api/v1/projects/unknown", true, 404)
	var home directoryResult
	if err := json.Unmarshal([]byte(request("GET", "/api/v1/projects", true, 200)), &home); err != nil {
		t.Fatal(err)
	}
	if p := home.Projects; len(p) != 3 || p[0].Epics[0].Status != "open" || p[1].Epics[0].Status != "closed" || p[2].State != "unavailable" {
		t.Fatalf("unexpected directory: %+v", home)
	}
	for _, tc := range []struct{ key, has, not string }{{"alpha", "Alpha proof", "Beta proof"}, {"beta", "Beta proof", "Alpha proof"}} {
		body := request("GET", "/api/v1/projects/"+tc.key+"/needs/same-id/nodes/same-id.1/evidence/proof-log", true, 200)
		if !strings.Contains(body, tc.has) || strings.Contains(body, tc.not) {
			t.Errorf("wrong evidence for %s: %s", tc.key, body)
		}
	}
	request("GET", "/api/v1/projects/offline/needs/same-id", true, 503)
	entries = entries[:1]
	request("GET", "/api/v1/projects/beta/needs/same-id/nodes/same-id.1/evidence/proof-log", true, 404)
}
