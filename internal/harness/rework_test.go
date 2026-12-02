package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reworkFixture() (issue, issue) {
	wa := attempt{ID: "10000000-0000-0000-0000-000000000001", Number: 1, Frame: 2}
	ra := attempt{ID: "20000000-0000-0000-0000-000000000001", Number: 1, Frame: 2, TargetAttempt: wa.ID}
	worker := issue{ID: "epic.1", Status: "closed", Labels: []string{"hv:node", "role:worker"}, Meta: Data{"hv_attempt": wa, "hv_acceptance": acceptanceReceipt{AttemptID: wa.ID, State: "accepted", Commit: strings.Repeat("a", 40)}}}
	review := issue{ID: "epic.2", Status: "open", Labels: []string{"hv:node", "role:checker"}, Meta: Data{"hv_target_bead": worker.ID, "hv_attempt": ra, "hv_acceptance": acceptanceReceipt{AttemptID: ra.ID, State: "rejected"}, "hv_submission": submission{AttemptID: ra.ID, Verdict: "conflict", Meaning: "unchanged", Material: true, MaterialDigest: proofDigest("Observed the wrong result")}}}
	return worker, review
}

func TestReworkRequiresCurrentUnmergedConflict(t *testing.T) {
	for name, invalid := range map[string]func(*issue, *issue){
		"merged":               func(w, r *issue) { w.Meta["hv_merged"] = true },
		"different target":     func(w, r *issue) { r.Meta["hv_target_bead"] = "epic.3" },
		"old worker frame":     func(w, r *issue) { a, _ := currentAttempt(*w); a.Frame--; w.Meta["hv_attempt"] = a },
		"exhausted checker":    func(w, r *issue) { r.Labels = append(r.Labels, "hv:exhausted") },
		"unverified conflict":  func(w, r *issue) { delete(r.Meta, "hv_acceptance") },
		"wrong target attempt": func(w, r *issue) { a, _ := currentAttempt(*r); a.TargetAttempt = a.ID; r.Meta["hv_attempt"] = a },
		"changed meaning": func(w, r *issue) {
			a, _ := currentAttempt(*r)
			s, _ := currentSubmission(*r, a)
			s.Meaning = "need"
			r.Meta["hv_submission"] = s
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, r := reworkFixture()
			invalid(&w, &r)
			if _, err := reworkSource(w, r, 2); err == nil {
				t.Fatal("ineligible rework accepted")
			}
		})
	}
}

func TestReworkFeedbackPinnedToProtectedMaterial(t *testing.T) {
	w, r := reworkFixture()
	ref, err := reworkSource(w, r, 2)
	if err != nil {
		t.Fatal(err)
	}
	e := Engine{state: t.TempDir()}
	dir := attemptDir(e.home(r.ID), ref.ReviewAttempt)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "report.md")
	text := "Observed the wrong result"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := e.reworkMaterial(w.ID, ref); err != nil || got != text {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reworkMaterial(w.ID, ref); err == nil {
		t.Fatal("accepted altered feedback")
	}
	ref.ReviewAttempt = "../outside"
	if _, err := e.reworkMaterial(w.ID, ref); err == nil {
		t.Fatal("accepted invalid attempt ID")
	}
}

func TestTakenReworkRequiresNewReviewEvenAtSameSHA(t *testing.T) {
	repo := workspaceTestRepo(t, t.TempDir(), "taken")
	head := workspaceGit(t, repo, "rev-parse", "HEAD")
	w, r := reworkFixture()
	wa, _ := currentAttempt(w)
	ra, _ := currentAttempt(r)
	wa.Number++
	wa.ID = "10000000-0000-0000-0000-000000000002"
	w.Meta["hv_attempt"] = wa
	w.Meta["hv_rework"] = reworkRef{Reviewer: r.ID}
	w.Meta["hv_acceptance"] = acceptanceReceipt{AttemptID: wa.ID, State: "accepted", Commit: head}
	r.Status = "closed"
	r.Meta["hv_acceptance"] = acceptanceReceipt{AttemptID: ra.ID, State: "accepted", Commit: head}
	if err := checkTakenReview(repo, 2, head, w, r); err == nil {
		t.Fatal("old review released repaired work")
	}
	ra.TargetAttempt = wa.ID
	r.Meta["hv_attempt"] = ra
	if err := checkTakenReview(repo, 2, head, w, r); err != nil {
		t.Fatal(err)
	}
}
