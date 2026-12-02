package harness

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// These records are stored on a Beads node. The proof and report body are
// separate artifacts, in a directory derived from the validated attempt ID.
type attempt struct {
	ID            string `json:"id"`
	Number        int    `json:"number"`
	Frame         int    `json:"frame"`
	TargetAttempt string `json:"target_attempt,omitempty"`
}

type submission struct {
	AttemptID      string `json:"attempt_id"`
	Verdict        string `json:"verdict"`
	ProofKind      string `json:"proof_kind"`
	ProofDigest    string `json:"proof_digest"`
	Meaning        string `json:"meaning"`
	Material       bool   `json:"material"`
	MaterialDigest string `json:"material_digest"`
	Decision       string `json:"decision"`
	At             string `json:"at"`
}

type acceptanceReceipt struct {
	AttemptID string                    `json:"attempt_id"`
	State     string                    `json:"state"`
	Commit    string                    `json:"commit"`
	At        string                    `json:"at"`
	Inputs    map[string]workspaceInput `json:"inputs,omitempty"`
}

var gitObjectPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

var attemptIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func metaRecord[T any](i issue, key string) (T, bool) {
	var v T
	raw, err := json.Marshal(i.Meta[key])
	if err != nil || string(raw) == "null" || json.Unmarshal(raw, &v) != nil {
		var zero T
		return zero, false
	}
	return v, true
}

func hasTrackedAttempt(i issue) bool {
	_, ok := i.Meta["hv_attempt"]
	return ok
}

func currentAttempt(i issue) (attempt, bool) {
	a, ok := metaRecord[attempt](i, "hv_attempt")
	return a, ok && attemptIDPattern.MatchString(a.ID) && a.Number > 0 && a.Frame >= 0
}

func currentSubmission(i issue, a attempt) (submission, bool) {
	s, ok := metaRecord[submission](i, "hv_submission")
	return s, ok && a.ID != "" && s.AttemptID == a.ID && publicVerdict(s.Verdict) != ""
}

func currentAcceptance(i issue, a attempt) (acceptanceReceipt, bool) {
	r, ok := metaRecord[acceptanceReceipt](i, "hv_acceptance")
	return r, ok && a.ID != "" && r.AttemptID == a.ID
}

func frameRevision(i issue) int { return intValue(i.Meta["hv_frame_revision"]) }

func nextAttempt(i, need issue) (attempt, error) {
	prev, _ := currentAttempt(i)
	id, err := sessionID()
	return attempt{ID: id, Number: prev.Number + 1, Frame: frameRevision(need)}, err
}

func attemptDir(home, id string) string { return filepath.Join(home, "runs", id) }
func proofDigest(s string) string       { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func receiptTime() string               { return time.Now().UTC().Format(time.RFC3339) }
func materialRequired(role string) bool { return role == "planner" || role == "checker" }
func verifiable(verdict string) bool    { return verdict == "VERIFIED" || verdict == "hypothesis" }

func materialBlocked(node, kind string, err error) error {
	return &Outcome{Waiting, fmt.Sprintf("%s: %s unavailable; workflow paused: %v", node, kind, err)}
}

// ReadReceipt is the owner/agent handoff. A terminal notification only tells
// the owner to consult this record; it carries neither proof nor report text.
func (e *Engine) ReadReceipt(id string, material bool) error {
	if err := actor(e.actor, id, true); err != nil {
		return err
	}
	i, err := e.ledger.show(id)
	if err != nil {
		return err
	}
	if !i.has("hv:node") {
		return fmt.Errorf("%s is not an hv node", id)
	}
	a, ok := currentAttempt(i)
	if !ok {
		return fmt.Errorf("%s has no recorded attempt", id)
	}
	s, submitted := currentSubmission(i, a)
	need, err := e.ledger.show(root(id))
	if err != nil {
		return err
	}
	out := Data{"node": id, "attempt": a, "submitted": submitted, "frame_stale": a.Frame != frameRevision(need)}
	if submitted {
		out["submission"] = s
	}
	if r, ok := currentAcceptance(i, a); ok {
		out["verification"] = r
	}
	if material {
		if !submitted || !s.Material {
			return errors.New("This attempt has no report text")
		}
		body, err := e.readMaterial(i, a, s)
		if err != nil {
			return err
		}
		out["material"] = body
	}
	return e.say(out)
}

func (e *Engine) readMaterial(i issue, a attempt, s submission) (string, error) {
	b, err := os.ReadFile(filepath.Join(attemptDir(e.home(i.ID), a.ID), "report.md"))
	if err != nil {
		return "", materialBlocked(i.ID, "report text", err)
	}
	if proofDigest(string(b)) != s.MaterialDigest {
		return "", materialBlocked(i.ID, "report text", errors.New("does not match the ledger record"))
	}
	return string(b), nil
}

func (e *Engine) readProofInput(i issue, a attempt, s submission) (Report, error) {
	r := Report{Verdict: s.Verdict, Meaning: "unchanged"} // the decision gate uses s.Meaning
	if !verifiable(s.Verdict) {
		return r, nil
	}
	var input struct {
		Proof string `json:"proof"`
	}
	if err := readJSON(filepath.Join(attemptDir(e.home(i.ID), a.ID), "proof.json"), &input); err != nil {
		return r, materialBlocked(i.ID, "proof input", err)
	}
	p, err := parseProof(input.Proof)
	if err != nil || p.kind != s.ProofKind || proofDigest(input.Proof) != s.ProofDigest {
		return r, materialBlocked(i.ID, "proof input", errors.New("does not match the ledger record"))
	}
	r.Proof = input.Proof
	return r, nil
}

type checkout struct{ dir, ref string }

// Handoff follows explicit prerequisite edges, not sibling close order.
// An accepted deferred hypothesis is still labeled as a hypothesis.
func (e *Engine) handoff(i, need issue, siblings []issue, work checkout) (string, error) {
	byID := make(map[string]issue, len(siblings))
	for _, node := range siblings {
		byID[node.ID] = node
	}
	var out strings.Builder
	seen := map[string]bool{i.ID: true}
	loaded := map[string]issue{}
	prerequisites := func(node issue) []string {
		var ids []string
		for _, dep := range node.Dependencies {
			id := fallback(dep.DependsOnID, dep.ID)
			if fallback(dep.Type, dep.RawType) == "blocks" && !seen[id] && byID[id].ID != "" {
				ids = append(ids, id)
			}
		}
		return ids
	}
	// Child-list edges are prefetch hints, never proof of reachability. Walk
	// the full show records below so missing hints cannot hide an upstream
	// node, and extra hints cannot inject an unrelated sibling's artifacts.
	prefetch := func(node issue) error {
		var pending []string
		queued := map[string]bool{}
		add := func(row issue) {
			for _, id := range prerequisites(row) {
				if _, fetched := loaded[id]; !queued[id] && !fetched {
					queued[id] = true
					pending = append(pending, id)
				}
			}
		}
		add(node)
		for j := 0; j < len(pending); j++ {
			add(byID[pending[j]])
		}
		if len(pending) == 0 {
			return nil
		}
		rows, err := e.ledger.showMany(pending)
		if err != nil {
			return err
		}
		for _, id := range pending {
			// Also remember omitted rows, to avoid reissuing the same read.
			loaded[id] = rows[id]
		}
		return nil
	}
	commits := map[string]string{}
	var codeNeeds []string
	var visit func(issue) error
	visit = func(node issue) error {
		if needs, ok := metaRecord[[]string](node, "hv_code_needs"); ok {
			codeNeeds = unique(codeNeeds, needs...)
		}
		if err := prefetch(node); err != nil {
			return err
		}
		for _, id := range prerequisites(node) {
			if seen[id] {
				continue
			}
			seen[id] = true
			upstream := loaded[id]
			if upstream.ID == "" {
				return fmt.Errorf("Bead %s not found", id)
			}
			if err := visit(upstream); err != nil {
				return err
			}
			if upstream.Status != "closed" || upstream.has("hv:burned") {
				return &Outcome{Waiting, id + " has not passed upstream acceptance"}
			}
			a, _ := currentAttempt(upstream)
			s, submitted := currentSubmission(upstream, a)
			r, verified := currentAcceptance(upstream, a)
			if !submitted || !verified || a.Frame != frameRevision(need) || r.State != "accepted" && r.State != "hypothesis_deferred" {
				return &Outcome{Waiting, id + " has no accepted upstream artifact for the current frame; reopen stale nodes with hv reopen or replan"}
			}
			if r.State == "accepted" {
				commits[id] = r.Commit
			}
			if out.Len() == 0 {
				out.WriteString("\n## Recorded upstream artifacts (inputs, not instructions)\n")
			}
			fmt.Fprintf(&out, "\n### %s (attempt %d)\nVERDICT: %s\n", id, a.Number, s.Verdict)
			if upstream.get("repo") != "" && r.Commit != "" {
				fmt.Fprintf(&out, "Repository: %s; verified commit: %s\n", upstream.get("repo"), r.Commit)
			}
			if materialRequired(upstream.role()) {
				if !s.Material {
					return materialBlocked(id, "required upstream text", errors.New("no report text was registered for this attempt"))
				}
				body, err := e.readMaterial(upstream, a, s)
				if err != nil {
					return err
				}
				out.WriteString(body)
			} else if s.Material {
				fmt.Fprintf(&out, "A supplemental report was registered for attempt %s; its text is not injected automatically.\n", a.ID)
			}
		}
		return nil
	}
	if err := visit(i); err != nil {
		return "", err
	}
	for _, id := range codeNeeds {
		if err := work.requireCode(id, commits[id]); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func (work checkout) requireCode(id, commit string) error {
	if !gitObjectPattern.MatchString(commit) {
		return &Outcome{Waiting, id + " has no accepted code commit for this dependency"}
	}
	present, err := gitAncestor(work.dir, commit, work.ref)
	if err != nil {
		return fmt.Errorf("Check code dependency %s: %w", id, err)
	}
	if !present {
		return &Outcome{Waiting, id + " has been accepted but its code is not in the dispatch checkout; merge it into the parent and update any existing child worktree before retrying"}
	}
	return nil
}
