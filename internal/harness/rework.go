package harness

import (
	"errors"
	"fmt"
)

// Keep findings in the reviewer's protected attempt directory. Only this
// explicit negative handoff is shared; ordinary prerequisites still need to pass.
type reworkRef struct {
	Reviewer      string `json:"reviewer"`
	ReviewAttempt string `json:"review_attempt"`
	Digest        string `json:"material_digest"`
	Commit        string `json:"commit"`
	Frame         int    `json:"frame"`
}

func (e *Engine) reworkMaterial(worker string, ref reworkRef) (string, error) {
	if !safeID(ref.Reviewer) || parent(ref.Reviewer) != parent(worker) || !attemptIDPattern.MatchString(ref.ReviewAttempt) || ref.Digest == "" {
		return "", errors.New("Invalid review feedback reference")
	}
	return e.readMaterial(issue{ID: ref.Reviewer}, attempt{ID: ref.ReviewAttempt}, submission{MaterialDigest: ref.Digest})
}

// A failed repair may already have added commits. Never start over from an
// empty checkout or silently substitute a different line of implementation.
func checkReworkCheckout(worker issue, dir string, need issue) error {
	ref, ok := metaRecord[reworkRef](worker, "hv_rework")
	if !ok || ref.Frame != frameRevision(need) {
		return nil
	}
	if !directory(dir) {
		return errors.New("The worktree containing the reviewed implementation is missing")
	}
	ok, err := gitAncestor(dir, ref.Commit, "HEAD")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("The worktree no longer contains the implementation sent for rework")
	}
	return nil
}

// Legacy reviews remain usable until the target has been sent for rework.
func reviewMatchesWorker(review attempt, worker issue) bool {
	if review.TargetAttempt == "" && worker.Meta["hv_rework"] == nil {
		return true
	}
	a, ok := currentAttempt(worker)
	return ok && worker.Status == "closed" && !worker.has("hv:burned") && review.TargetAttempt == a.ID
}

func reworkSource(worker, review issue, frame int) (reworkRef, error) {
	if worker.role() != "worker" || !worker.has("hv:node") || worker.Status != "closed" || worker.has("hv:burned") || worker.has("hv:exhausted") || worker.get("merged") == "true" {
		return reworkRef{}, errors.New("Rework requires an unmerged, accepted worker")
	}
	wa, valid := currentAttempt(worker)
	accepted, ok := currentAcceptance(worker, wa)
	if !valid || !ok || accepted.State != "accepted" || !gitObjectPattern.MatchString(accepted.Commit) || wa.Frame != frame {
		return reworkRef{}, errors.New("The worker needs an acceptance for a commit in the current frame")
	}
	if review.role() != "checker" || !review.has("hv:node") || review.get("target_bead") != worker.ID {
		return reworkRef{}, errors.New("The named checker does not review this worker")
	}
	if review.has("hv:burned") || review.has("hv:exhausted") {
		return reworkRef{}, errors.New("The review has been discarded or exhausted; replan instead")
	}
	ra, valid := currentAttempt(review)
	if !valid || ra.Frame != frame || ra.TargetAttempt != wa.ID {
		return reworkRef{}, errors.New("The review is not bound to the current worker attempt and frame; obtain a fresh review")
	}
	s, submitted := currentSubmission(review, ra)
	r, checked := currentAcceptance(review, ra)
	if review.Status != "open" || !submitted || s.Meaning != "unchanged" || s.Verdict != "conflict" || !s.Material || !checked || r.State != "rejected" {
		return reworkRef{}, errors.New("Use a rejected review conflict with recorded findings and unchanged meaning")
	}
	return reworkRef{Reviewer: review.ID, ReviewAttempt: ra.ID, Digest: s.MaterialDigest, Commit: accepted.Commit, Frame: frame}, nil
}

func (e *Engine) Rework(id, reviewer string) error {
	if e.actor == "" || !safeID(id) || !safeID(reviewer) || parent(id) != e.actor || parent(reviewer) != e.actor || reviewer == id {
		return errors.New("Only the direct owner can rework a worker using its sibling review")
	}
	return e.lock(func() error {
		if err := e.requireOwner(e.actor); err != nil {
			return err
		}
		w, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		v, err := e.ledger.show(reviewer)
		if err != nil {
			return err
		}
		need, err := e.ledger.show(root(id))
		if err != nil {
			return err
		}
		if need.Status == "closed" || need.has("hv:accepted") {
			return errors.New("Cannot rework a delivered Epic")
		}
		ref, err := reworkSource(w, v, frameRevision(need))
		if err != nil {
			return err
		}
		if _, err := e.reworkMaterial(id, ref); err != nil {
			return err
		}
		head, err := cleanHead(w.get("workdir"))
		if err != nil {
			return err
		}
		if head != ref.Commit {
			return errors.New("The worker checkout is not at the accepted commit; inspect it before replanning")
		}
		// Keep the old attempt number and artifacts, but never let accept reuse
		// its submission in the window before the owner dispatches a fresh attempt.
		if err := e.ledger.update(id, change{status: "open", meta: Data{"hv_rework": ref, "hv_submission": nil, "hv_acceptance": nil, "hv_verdict": ""}, note: fmt.Sprintf("REWORK from review %s attempt %s", reviewer, ref.ReviewAttempt)}); err != nil {
			return err
		}
		next := "spawn"
		if w.get("taken_by") != "" {
			next = "take"
		}
		return e.say(Data{"rework": id, "review": reviewer, "next": "hv " + next + " " + id})
	})
}
