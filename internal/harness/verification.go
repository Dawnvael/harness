package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

func (e *Engine) decision(node, title, kind, desc string, meta Data) (string, error) {
	meta["hv_kind"] = kind
	meta["hv_from"] = node
	id, err := e.ledger.create(title, "decision", "", desc, "", []string{"hv:decision", "close:human", "kind:" + kind, "need:" + root(node)}, nil, meta)
	if err != nil {
		return "", err
	}
	return id, e.ledger.block(node, id)
}
func (e *Engine) Report(node, attemptID, bodyFile string, r Report) error {
	if e.actor == "" {
		return errors.New("Only an agent can report (HV_BEAD is missing)")
	}
	node = fallback(node, e.actor)
	var submitted submission
	if err := e.lock(func() error {
		i, err := e.ledger.show(node)
		if err != nil {
			return err
		}
		if !i.has("hv:node") || node != e.actor && i.get("taken_by") != e.actor {
			return errors.New("You can only report for your own node or a step you took")
		}
		if i.Status != "in_progress" {
			return errors.New("Cannot report: the node is not in progress")
		}
		a, ok := currentAttempt(i)
		if node == e.actor {
			// An old process cannot override its own attempt through a flag.
			attemptID = os.Getenv("HV_ATTEMPT")
		}
		if !ok || attemptID != a.ID {
			return errors.New("The report does not belong to the current attempt; redispatch or use the --attempt ID returned by hv take")
		}
		if _, ok := currentSubmission(i, a); ok {
			return errors.New("This attempt already submitted a report; use hv receipt to inspect it")
		}
		need, err := e.ledger.show(root(node))
		if err != nil {
			return err
		}
		if a.Frame != frameRevision(need) {
			return &Outcome{Waiting, "The dispatch frame is outdated; recheck and redispatch against the current frame"}
		}
		p, err := checkProof(r, i.role(), fallback(i.get("proof"), "ran"))
		if err != nil {
			return err
		}
		kind, suggestion, _ := parseMeaning(r.Meaning)
		if bodyFile != "" {
			body, err := os.ReadFile(bodyFile)
			if err != nil {
				return materialBlocked(node, "report input", err)
			}
			if !utf8.Valid(body) || strings.ContainsRune(string(body), 0) {
				return materialBlocked(node, "report input", errors.New("The report is not UTF-8 text; check its encoding or access policy"))
			}
			r.Body = string(body)
		}
		hasBody := strings.TrimSpace(r.Body) != ""
		if i.get("target_bead") != "" && r.Verdict == "conflict" && kind == "unchanged" && !hasBody && strings.TrimSpace(r.Note) == "" {
			return errors.New("Report the review counterexample (trigger, expected and observed behavior) with --note or --body-file")
		}
		if materialRequired(i.role()) && verifiable(r.Verdict) && !hasBody {
			return materialBlocked(node, "required report text", errors.New("Use --body-file to submit the claim or the review findings"))
		}
		material := hasBody || strings.TrimSpace(r.Premise+r.Principles+r.Note) != ""
		dir := attemptDir(e.home(node), a.ID)
		if material || p.kind != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				return materialBlocked(node, "attempt directory", err)
			}
		}
		if p.kind != "" {
			if err := writeJSON(filepath.Join(dir, "proof.json"), Data{"proof": r.Proof}); err != nil {
				return materialBlocked(node, "proof input", err)
			}
		}
		var materialDigest string
		if material {
			text := r.render()
			materialDigest = proofDigest(text)
			if err := write(filepath.Join(dir, "report.md"), text); err != nil {
				return materialBlocked(node, "report text", err)
			}
		}
		submitted = submission{AttemptID: a.ID, Verdict: r.Verdict, ProofKind: p.kind, Meaning: kind, Material: material, MaterialDigest: materialDigest, At: receiptTime()}
		if p.kind != "" {
			submitted.ProofDigest = proofDigest(r.Proof)
		}
		if kind != "unchanged" {
			id, err := e.meaningDecision(node, a, kind, suggestion, need)
			if err != nil {
				return err
			}
			submitted.Decision = id
		}
		note := fmt.Sprintf("REPORT %s | attempt %s | proof kind %s | meaning %s", r.Verdict, a.ID, p.kind, kind)
		return e.ledger.update(node, change{note: note, meta: Data{"hv_submission": submitted, "hv_verdict": r.Verdict, "hv_meaning": kind}})
	}); err != nil {
		return err
	}
	if t := os.Getenv("HV_PARENT_TERM"); node == e.actor && t != "" {
		e.hc.send(t, fmt.Sprintf("hv: Node %s submitted attempt %s; use hv receipt %s to inspect it.", node, submitted.AttemptID, node))
	}
	return e.say(Data{"reported": node, "attempt_id": submitted.AttemptID, "verdict": submitted.Verdict, "meaning": submitted.Meaning, "waiting_human": submitted.Decision})
}

func (e *Engine) meaningDecision(node string, a attempt, kind, suggestion string, need issue) (string, error) {
	// Reuse a decision if a previous write established the gate but failed to
	// publish the submission. A partial write must never bypass the gate.
	decisions, err := e.ledger.list("open,in_progress,blocked,closed", "hv:decision", "need:"+need.ID)
	if err != nil {
		return "", err
	}
	for _, d := range decisions {
		if d.get("from") == node && d.get("attempt_id") == a.ID {
			if d.get("field") != kind || d.get("proposed") != suggestion {
				return "", errors.New("This attempt already has a different frame-change decision; it cannot be overwritten")
			}
			row, err := e.ledger.show(node)
			if err != nil {
				return "", err
			}
			if d.Status != "closed" && !slices.Contains(row.blockers(), d.ID) {
				return d.ID, e.ledger.block(node, d.ID)
			}
			return d.ID, nil
		}
	}
	old := need.get("frame_" + kind)
	return e.decision(node, "Proposed frame change for this attempt", "meaning", fmt.Sprintf("Previous statement: %s\nProposed statement: %s\nFrom: %s", old, suggestion, node), Data{
		"hv_attempt_id": a.ID, "hv_field": kind, "hv_proposed": suggestion, "hv_previous": old,
	})
}

func (e *Engine) Ask(question, kind string) error {
	if e.actor == "" {
		return errors.New("Only an agent can raise a question")
	}
	return e.lock(func() error {
		id, err := e.decision(e.actor, shorten(question, 80), kind, question, Data{})
		if err != nil {
			return err
		}
		return e.say(Data{"asked": id, "blocks": e.actor})
	})
}
func (e *Engine) Answer(id, choice, text string, adopt bool) error {
	if e.actor != "" {
		return errors.New("Only a human can answer a decision")
	}
	return e.lock(func() error {
		i, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		if !i.has("hv:decision") {
			return fmt.Errorf("%s is not a human decision", id)
		}
		if i.Status == "closed" {
			return fmt.Errorf("%s has already been answered", id)
		}
		source := i.get("from")
		if i.get("kind") == "repo-write" && (adopt || choice != "approve" && choice != "deny") {
			return errors.New("Repository write decisions require --choice approve or --choice deny")
		}
		reason := choice
		if adopt {
			field := i.get("field")
			if i.get("kind") != "meaning" || field != "need" && field != "data" {
				return errors.New("--adopt is only valid for decisions that propose a new frame")
			}
			req, err := e.ledger.show(root(source))
			if err != nil {
				return err
			}
			if dAttempt := i.get("attempt_id"); dAttempt != "" {
				origin, err := e.ledger.show(source)
				if err != nil {
					return err
				}
				a, _ := currentAttempt(origin)
				s, submitted := currentSubmission(origin, a)
				if !submitted || a.ID != dAttempt || s.Decision != id || a.Frame != frameRevision(req) {
					return &Outcome{Waiting, "The decision does not belong to a submitted attempt under the current frame; do not adopt an old proposal"}
				}
			}
			need, data := req.get("frame_need"), req.get("frame_data")
			text = fallback(text, i.get("proposed"))
			if field == "data" {
				data = text
			} else {
				need = text
			}
			if err := e.ledger.update(req.ID, change{acceptance: frameText(need, data), meta: Data{"hv_frame_" + field: text, "hv_frozen": true, "hv_frame_revision": frameRevision(req) + 1}, note: fmt.Sprintf("Human adopted a frame change (%s): %s", field, text)}); err != nil {
				return err
			}
			reason += " (adopted the new statement)"
		}
		if err := e.ledger.close(id, reason, false); err != nil {
			return err
		}
		notified := []string{}
		for _, n := range []string{source, parent(source)} {
			if n == "" {
				continue
			}
			terms, err := e.terminals(false, "bead="+n)
			if err != nil {
				continue
			}
			for _, t := range terms {
				if e.hc.send(t.Address, fmt.Sprintf("hv: A human answered decision %s; recheck %s and the current frame.", id, source)) {
					notified = append(notified, t.Address)
				}
			}
		}
		return e.say(Data{"answered": id, "choice": choice, "adopted": adopt, "notified": notified})
	})
}
func requireExecutable(bin string) error {
	_, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("Cannot find %s; run hv doctor to check dependencies", bin)
	}
	return nil
}
func (e *Engine) runProof(work string, p proof, timeout int, policy Policy, managedEnv []string) (bool, string) {
	if why := commandRefusal(p.argv, policy); why != "" {
		return false, why
	}
	bin := p.argv[0]
	if strings.ContainsRune(bin, '/') || runtime.GOOS == "windows" && strings.ContainsRune(bin, '\\') {
		if !filepath.IsAbs(bin) {
			bin = filepath.Join(work, bin)
		}
	}
	if runtime.GOOS == "windows" {
		resolved, err := exec.LookPath(bin)
		if err != nil {
			return false, err.Error()
		}
		if !strings.EqualFold(filepath.Ext(resolved), ".exe") && !strings.EqualFold(filepath.Ext(resolved), ".com") {
			return false, "A proof command must be a native executable"
		}
		bin = resolved
	}
	env := []string{}
	keys := policy.Proof.Env
	if runtime.GOOS == "windows" {
		keys = unique(keys, "SystemRoot")
	}
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok && !strings.HasPrefix(strings.ToUpper(k), "HV_WT_") {
			env = append(env, k+"="+v)
		}
	}
	argv := p.argv[1:]
	if e.workspace != nil && len(e.workspace.Launcher) > 0 {
		env = append(env, "HV_WORKSPACE="+e.project, "HV_WORKDIR="+work, "HV_ROLE=proof")
		argv = append(slices.Clone(e.workspace.Launcher[1:]), append([]string{bin}, argv...)...)
		bin = e.workspace.Launcher[0]
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	r, err := run(ctx, work, append(env, managedEnv...), bin, argv...)
	if err != nil {
		return false, err.Error()
	}
	text := []rune(strings.TrimSpace(r.stdout + r.stderr))
	if len(text) > 2000 {
		text = text[len(text)-2000:]
	}
	return r.code == 0, fmt.Sprintf("exit %d\n%s", r.code, string(text))
}
func (e *Engine) deferredProofs(children []issue, frame int) ([]string, error) {
	var proofs []string
	for _, child := range children {
		if child.Status != "closed" || !child.closedWith("hypothesis") || child.has("hv:burned") {
			continue
		}
		child, err := e.ledger.show(child.ID)
		if err != nil {
			return nil, err
		}
		a, _ := currentAttempt(child)
		s, submitted := currentSubmission(child, a)
		verified, accepted := currentAcceptance(child, a)
		if !submitted || !accepted || a.Frame != frame || s.Verdict != "hypothesis" || verified.State != "hypothesis_deferred" {
			return nil, materialBlocked(child.ID, "deferred verification", errors.New("no valid reference for the current frame; use hv reopen on the stale hypothesis and verify it again"))
		}
		r, err := e.readProofInput(child, a, s)
		if err != nil {
			return nil, err
		}
		proofs = append(proofs, r.Proof)
	}
	return proofs, nil
}

func (e *Engine) verify(i issue, r Report, deferred []string, snapshot proofWorkspace, policy Policy, log *strings.Builder) (bool, string, error) {
	p, err := checkProof(r, i.role(), fallback(i.get("proof"), "ran"))
	if err != nil {
		return false, "", err
	}
	if r.Verdict != "VERIFIED" && r.Verdict != "hypothesis" {
		return false, "Reported verdict: " + r.Verdict, nil
	}
	if r.Verdict == "hypothesis" {
		if why := commandRefusal(p.argv, policy); why != "" {
			fmt.Fprintf(log, "hypothesis %s -> refused: %s\n", r.Proof, why)
			return false, why, nil
		}
		fmt.Fprintf(log, "hypothesis %s -> deferred\n", r.Proof)
		return true, "Hypothesis recorded; its proof will run during parent acceptance", nil
	}
	work := fallback(snapshot.dir, i.get("workdir"))
	if !directory(work) {
		return false, "The node has no available working directory", nil
	}
	timeout := intValue(i.Meta["hv_timeout"])
	if timeout <= 0 {
		timeout = e.policy.Timeout
	}
	if p.kind == "file" {
		why, err := fileRefusal(work, p)
		if err != nil {
			return false, "", materialBlocked(i.ID, "source proof", err)
		}
		fmt.Fprintf(log, "file %s -> %s\n", r.Proof, fallback(why, "ok"))
		if why != "" {
			return false, why, nil
		}
	} else {
		ok, out := e.runProof(work, p, timeout, policy, snapshot.env())
		fmt.Fprintf(log, "ran %s -> %s\n", r.Proof, out)
		if !ok {
			return false, fallback(textLines(out)[0], "The proof command failed"), nil
		}
	}
	for _, line := range deferred {
		p, err := parseProof(line)
		if err != nil {
			return false, "", err
		}
		if p.kind != "ran" {
			return false, "", errors.New("Deferred verification requires a command")
		}
		ok, out := e.runProof(work, p, timeout, policy, snapshot.env())
		fmt.Fprintf(log, "deferred %s -> %s\n", line, out)
		if !ok {
			return false, "The hypothesis did not hold: " + line, nil
		}
	}
	return true, "Proof passed", nil
}

// Taken work lands directly on the owner's branch and never passes through
// Merge. Apply any declared review for that work at the owner's acceptance.
func checkTakenReviews(owner issue, children []issue, frame int, head string) error {
	byID := make(map[string]issue, len(children))
	for _, child := range children {
		byID[child.ID] = child
	}
	for _, reviewer := range children {
		worker := byID[reviewer.get("target_bead")]
		if reviewer.role() != "checker" || worker.get("taken_by") != owner.ID || worker.has("hv:burned") {
			continue
		}
		if err := checkTakenReview(owner.get("workdir"), frame, head, worker, reviewer); err != nil {
			return err
		}
	}
	return nil
}

func checkTakenReview(dir string, frame int, head string, worker, reviewer issue) error {
	var commits [2]string
	for n, node := range []issue{worker, reviewer} {
		a, _ := currentAttempt(node)
		r, ok := currentAcceptance(node, a)
		if node.Status != "closed" || node.has("hv:burned") || !ok || a.Frame != frame || r.State != "accepted" || !gitObjectPattern.MatchString(r.Commit) {
			return &Outcome{Waiting, node.ID + " must pass acceptance in the current frame before delivering taken work " + worker.ID}
		}
		if n == 1 && !reviewMatchesWorker(a, worker) {
			return &Outcome{Waiting, reviewer.ID + " must review the current worker attempt"}
		}
		commits[n] = r.Commit
	}
	for _, pair := range [][2]string{{commits[0], commits[1]}, {commits[1], head}} {
		ok, err := gitAncestor(dir, pair[0], pair[1])
		if err != nil {
			return err
		}
		if !ok {
			return &Outcome{Waiting, reviewer.ID + " did not pass review for the taken work on the branch being delivered"}
		}
	}
	return nil
}

func (e *Engine) Accept(id string) error {
	return e.lock(func() error {
		if err := actor(e.actor, id, false); err != nil {
			return err
		}
		i, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		if !i.has("hv:node") || i.Status == "closed" || i.has("hv:burned") || i.has("hv:exhausted") {
			return fmt.Errorf("%s is not eligible for acceptance", id)
		}
		a, ok := currentAttempt(i)
		if !ok {
			return fmt.Errorf("%s has no current attempt; redispatch legacy work before submitting a new report", id)
		}
		s, ok := currentSubmission(i, a)
		if !ok {
			return fmt.Errorf("%s has no report for attempt %d; use hv receipt to inspect it", id, a.Number)
		}
		if old, ok := currentAcceptance(i, a); ok {
			if old.State == "rejected" || parent(id) == "" && i.has("hv:accepted") {
				return errors.New("This attempt already has an acceptance result; use hv receipt to inspect it")
			}
		}
		if target := i.get("target_bead"); target != "" {
			w, err := e.ledger.show(target)
			if err != nil {
				return err
			}
			if !reviewMatchesWorker(a, w) {
				return &Outcome{Waiting, "This review is not for the current accepted worker attempt; redispatch the checker"}
			}
		}
		if err := e.checkReceiptDecision(i, a, s); err != nil {
			return err
		}
		need, err := e.ledger.show(root(id))
		if err != nil {
			return err
		}
		if a.Frame != frameRevision(need) {
			return &Outcome{Waiting, "The report is based on an old frame; recheck and redispatch against the current frame"}
		}
		if materialRequired(i.role()) && verifiable(s.Verdict) {
			if !s.Material {
				return materialBlocked(id, "required report text", errors.New("no report text was registered for this attempt"))
			}
			if _, err := e.readMaterial(i, a, s); err != nil {
				return err
			}
		}
		r, err := e.readProofInput(i, a, s)
		if err != nil {
			return err
		}
		var commit string
		var delayed []string
		var inputs map[string]workspaceInput
		var snapshot proofWorkspace
		repo, err := e.repo(i)
		if err != nil {
			return err
		}
		if r.Verdict == "VERIFIED" {
			gitProof := e.workspace == nil || repo.Path != "" || i.get("target_bead") != ""
			if e.workspace != nil && gitProof {
				if i.get("target_bead") != "" {
					target, err := e.ledger.show(i.get("target_bead"))
					if err != nil {
						return err
					}
					repo, err = e.repo(target)
					if err != nil {
						return err
					}
				}
				if err := e.checkWorkspaceProofCheckout(i, repo, need); err != nil {
					return err
				}
			}
			if gitProof {
				commit, err = cleanHead(i.get("workdir"))
				if err != nil {
					return materialBlocked(id, "commit under verification", err)
				}
			}
			if i.role() == "owner" {
				children, err := e.children(i.ID)
				if err != nil {
					return err
				}
				if e.workspace != nil {
					if i.has("hv:need") {
						inputs, err = e.workspaceInputs(i, children)
						if err != nil {
							return err
						}
						var cleanup func()
						snapshot, cleanup, err = e.proofSnapshots(inputs, e.workspace.Primary)
						if err != nil {
							return materialBlocked(id, "workspace proof snapshots", err)
						}
						defer cleanup()
					} else if err := e.checkWorkspaceChildren(i, children, a.Frame, commit); err != nil {
						return err
					}
				}
				if err := checkTakenReviews(i, children, a.Frame, commit); err != nil {
					return err
				}
				delayed, err = e.deferredProofs(children, a.Frame)
				if err != nil {
					return err
				}
			}
		}

		var log strings.Builder
		fmt.Fprintf(&log, "# %s accept %s by %s attempt %s\n%s\n", time.Now().Format(time.RFC3339), id, fallback(e.actor, "human operator"), a.ID, r.header())
		for _, name := range sortedRepoNames(inputs) {
			fmt.Fprintf(&log, "input %s %s\n", name, inputs[name].Commit)
		}
		ok, why, err := e.verify(i, r, delayed, snapshot, e.policyFor(repo), &log)
		if err != nil {
			return err
		}
		if ok && inputs != nil {
			if err := snapshot.recheck(inputs); err != nil {
				return err
			}
			children, err := e.children(i.ID)
			if err != nil {
				return err
			}
			latest, err := e.workspaceInputs(i, children)
			if err != nil {
				return err
			}
			if !maps.Equal(inputs, latest) {
				return &Outcome{Waiting, "Repository deliveries changed while the proof ran"}
			}
		}
		if ok && commit != "" {
			if e.workspace != nil {
				if err := e.checkWorkspaceProofCheckout(i, repo, need); err != nil {
					return err
				}
			}
			head, err := cleanHead(i.get("workdir"))
			if err != nil || head != commit {
				return &Outcome{Waiting, "The worktree or HEAD changed during verification; this attempt was not accepted"}
			}
		}
		review := acceptanceReceipt{AttemptID: a.ID, State: "rejected", Commit: "", At: receiptTime()}
		result := "REJECTED"
		if ok {
			result, review.State, review.Commit, review.Inputs = "ACCEPTED", "accepted", commit, inputs
			if r.Verdict == "hypothesis" {
				review.State = "hypothesis_deferred"
			}
		}
		fmt.Fprintf(&log, "=> %s: %s\n\n", result, why)
		if err := appendFile(filepath.Join(e.home(id), "proof.log"), log.String()); err != nil {
			return materialBlocked(id, "audit log", err)
		}
		terms, err := e.terminals(false, "bead="+id)
		if err != nil {
			return err
		}
		meta := Data{"hv_acceptance": review}
		if ok && parent(id) == "" {
			if err := e.ledger.update(id, change{meta: meta, labels: []string{"hv:accepted"}, note: result + " attempt " + a.ID}); err != nil {
				return err
			}
		} else if ok {
			if err := e.ledger.update(id, change{meta: meta}); err != nil {
				return err
			}
			if err := e.ledger.close(id, r.Verdict+": "+review.State, false); err != nil {
				return err
			}
		} else {
			fails := intValue(i.Meta["hv_fail_count"]) + 1
			meta["hv_fail_count"] = fails
			var marks []string
			if fails >= e.policy.MaxFailures {
				marks = []string{"hv:exhausted"}
			}
			if err := e.ledger.update(id, change{status: "open", meta: meta, labels: marks, note: fmt.Sprintf("REJECTED (failure %d): attempt %s", fails, a.ID)}); err != nil {
				return err
			}
		}
		for _, t := range terms {
			e.hc.kill(t.Address)
		}
		if ok {
			out := Data{"accepted": id, "attempt_id": a.ID, "verdict": r.Verdict, "why": why}
			if inputs != nil {
				out["inputs"] = inputs
			}
			return e.say(out)
		}
		fails := meta["hv_fail_count"].(int)
		if err := e.say(Data{"rejected": id, "attempt_id": a.ID, "why": why, "fail_count": fails, "exhausted": fails >= e.policy.MaxFailures}); err != nil {
			return err
		}
		return &Outcome{Rejected, why}
	})
}

func (e *Engine) checkReceiptDecision(i issue, a attempt, s submission) error {
	var waiting, upstream []string
	for _, dep := range i.blockers() {
		b, err := e.ledger.show(dep)
		if err != nil {
			return err
		}
		if b.has("hv:decision") {
			waiting = append(waiting, dep)
		} else {
			upstream = append(upstream, dep)
		}
	}
	if len(waiting) > 0 {
		return &Outcome{Waiting, i.ID + " is waiting for a human decision: " + strings.Join(waiting, ", ")}
	}
	if len(upstream) > 0 {
		return &Outcome{Waiting, i.ID + " is still blocked by prerequisites: " + strings.Join(upstream, ", ")}
	}
	if s.Meaning == "unchanged" {
		return nil
	}
	if !safeID(s.Decision) || s.Decision == "" {
		return &Outcome{Waiting, "This frame change is missing a valid human decision"}
	}
	d, err := e.ledger.show(s.Decision)
	if err != nil {
		return err
	}
	if d.Status != "closed" || !d.has("hv:decision") || d.get("attempt_id") != a.ID || d.get("from") != i.ID || d.get("field") != s.Meaning {
		return &Outcome{Waiting, "This frame change does not yet have a matching human decision"}
	}
	return nil
}

func cleanHead(work string) (string, error) {
	if !directory(work) {
		return "", errors.New("The node has no available working directory")
	}
	status, err := git(work, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if status != "" {
		return "", errors.New("The worktree has uncommitted changes; commit them first")
	}
	return git(work, "rev-parse", "HEAD")
}

func (e *Engine) Merge(id string) error {
	return e.lock(func() error {
		if err := actor(e.actor, id, false); err != nil {
			return err
		}
		i, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		if i.Status != "closed" || i.has("hv:burned") {
			return fmt.Errorf("Cannot merge %s before acceptance", id)
		}
		b, dir := i.get("branch"), i.get("workdir")
		if b == "" || parent(id) == "" {
			return fmt.Errorf("%s has no child branch to merge", id)
		}
		if directory(dir) {
			s, err := git(dir, "status", "--porcelain")
			if err != nil {
				return err
			}
			if s != "" {
				return fmt.Errorf("The worktree for %s has uncommitted changes; commit them before merging", id)
			}
		}
		sibs, err := e.ledger.children(parent(id))
		if err != nil {
			return err
		}
		var pending []string
		for _, s := range sibs {
			if s.get("target_bead") == id && (s.Status != "closed" || s.has("hv:burned")) {
				pending = append(pending, s.ID)
			}
		}
		if len(pending) > 0 {
			return fmt.Errorf("%s is waiting for review %s; the review must pass before merging", id, strings.Join(pending, ", "))
		}
		p, err := e.ledger.show(parent(id))
		if err != nil {
			return err
		}
		target := p.get("workdir")
		laneDelivery := e.workspace != nil && i.get("lane") == "yes"
		if e.workspace != nil {
			repo, err := e.repo(i)
			if err != nil {
				return err
			}
			need, err := e.ledger.show(root(id))
			if err != nil {
				return err
			}
			if err := e.checkRepoWrite(i, need, repo); err != nil {
				return err
			}
			expectedDir, expectedBranch := e.nodePaths(i)
			if !samePath(dir, expectedDir) || b != expectedBranch {
				return errors.New("Node does not have its expected managed worktree")
			}
			if err := e.validateManagedBranch(repo, b); err != nil {
				return err
			}
			if directory(dir) || laneDelivery {
				if err := e.validateCheckout(repo, dir, b); err != nil {
					return err
				}
			}
			if laneDelivery {
				if !p.has("hv:need") {
					return errors.New("A repository delivery must belong directly to its Epic")
				}
				target = dir
			} else {
				if p.get("repo") != i.get("repo") {
					return errors.New("Cannot merge changes across repositories")
				}
				if err := e.validateCheckout(repo, target, p.get("branch")); err != nil {
					return err
				}
				if head, err := mergeHead(target); err != nil {
					return err
				} else if head == "" {
					if _, err := cleanHead(target); err != nil {
						return fmt.Errorf("Receiving worktree is not clean: %w", err)
					}
				}
			}
		}
		if !directory(target) {
			return errors.New("The receiving worktree is not available")
		}

		mergeRef, err := git(target, "rev-parse", "--verify", "refs/heads/"+b)
		if err != nil {
			return err
		}
		if hasTrackedAttempt(i) {
			a, ok := currentAttempt(i)
			if !ok {
				return errors.New("The current attempt record is invalid; legacy merge rules do not apply")
			}
			record, verified := currentAcceptance(i, a)
			if !verified || record.State != "accepted" || record.Commit == "" {
				return errors.New("This attempt has no acceptance record tied to a commit")
			}
			need, err := e.ledger.show(root(id))
			if err != nil {
				return err
			}
			if a.Frame != frameRevision(need) {
				return &Outcome{Waiting, "Acceptance is based on an old frame; use hv reopen and renew acceptance before merging"}
			}
			if mergeRef != record.Commit {
				return &Outcome{Waiting, "HEAD differs from the accepted commit; recheck before merging"}
			}
			for _, sibling := range sibs {
				if sibling.get("target_bead") != id {
					continue
				}
				sibling, err := e.ledger.show(sibling.ID)
				if err != nil {
					return err
				}
				reviewAttempt, _ := currentAttempt(sibling)
				review, ok := currentAcceptance(sibling, reviewAttempt)
				if !reviewMatchesWorker(reviewAttempt, i) {
					return &Outcome{Waiting, sibling.ID + " must review the current worker attempt; reopen and redispatch the checker"}
				}
				if !ok || review.State != "accepted" || review.Commit != mergeRef || reviewAttempt.Frame != a.Frame {
					return &Outcome{Waiting, sibling.ID + " was not accepted for the commit and frame being merged"}
				}
			}
		}
		if laneDelivery {
			if !hasTrackedAttempt(i) {
				return errors.New("Repository delivery has no acceptance receipt")
			}
			if err := e.ledger.update(id, change{meta: Data{"hv_merged": true, "hv_delivered_commit": mergeRef}, note: "DELIVERED " + i.get("repo") + " " + mergeRef}); err != nil {
				return err
			}
			return e.say(Data{"delivered": id, "repo": i.get("repo"), "commit": mergeRef})
		}
		if err := mergeCommit(target, b, mergeRef); err != nil {
			return err
		}
		if err := e.ledger.update(id, change{meta: Data{"hv_merged": true}, note: "MERGED into " + p.get("branch")}); err != nil {
			return fmt.Errorf("Merged %s, but could not record it; retry hv merge before cleaning up: %w", id, err)
		}
		result := Data{"merged": id, "into": p.get("branch")}
		if err := cleanupMergedWorktree(target, dir, b, mergeRef); err != nil {
			result["cleanup_warning"] = err.Error()
		}
		return e.say(result)
	})
}

// Reopen renews stale frame or review evidence without rewriting dependency edges.
// Only the direct parent may select which accepted steps to revisit.
func (e *Engine) Reopen(id string) error {
	return e.lock(func() error {
		if parent(id) == "" {
			return errors.New("Only stale child nodes can be reopened; redispatch an eligible Epic root with hv spawn")
		}
		if err := actor(e.actor, id, false); err != nil {
			return err
		}
		i, err := e.ledger.show(id)
		if err != nil {
			return err
		}
		need, err := e.ledger.show(root(id))
		if err != nil {
			return err
		}
		if err := reopenStale(i, frameRevision(need)); err != nil {
			a, _ := currentAttempt(i)
			r, ok := currentAcceptance(i, a)
			if i.Status != "closed" || i.has("hv:burned") || !ok || r.State != "accepted" {
				return err
			}
			if target := i.get("target_bead"); i.role() == "checker" && target != "" {
				w, loadErr := e.ledger.show(target)
				if loadErr != nil {
					return loadErr
				}
				if w.Status != "closed" || w.Meta["hv_rework"] == nil || reviewMatchesWorker(a, w) {
					return err
				}
			} else if e.workspace == nil || i.get("lane") != "yes" {
				return err
			}
		}
		if err := e.ledger.update(id, change{status: "open", meta: Data{"hv_merged": false, "hv_delivered_commit": ""}, note: "REOPENED for verification under the current frame"}); err != nil {
			return err
		}
		return e.say(Data{"reopened": id, "frame_revision": frameRevision(need)})
	})
}

func reopenStale(i issue, frame int) error {
	a, _ := currentAttempt(i)
	r, ok := currentAcceptance(i, a)
	if !i.has("hv:node") || i.Status != "closed" || i.has("hv:burned") || i.has("hv:exhausted") || !ok || (r.State != "accepted" && r.State != "hypothesis_deferred") || a.Frame >= frame {
		return fmt.Errorf("%s is not a closed, accepted child with an outdated frame", i.ID)
	}
	return nil
}

func (e *Engine) Burn(id, reason string) error {
	if parent(id) == "" {
		return errors.New("The Epic root cannot be discarded; it stays open until a human closes it")
	}
	if e.actor != "" {
		if err := actor(e.actor, id, false); err != nil {
			return err
		}
	}
	return e.lock(func() error {
		nodes, err := e.subtree(id)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(nodes))
		for _, n := range nodes {
			ids = append(ids, n.ID)
			terms, err := e.terminals(false, "bead="+n.ID)
			if err != nil {
				return err
			}
			for _, t := range terms {
				e.hc.kill(t.Address)
			}
		}
		for j := len(nodes) - 1; j >= 0; j-- {
			n := nodes[j]
			b, dir := n.get("branch"), n.get("workdir")
			if b != "" && dir != "" {
				if e.workspace != nil {
					r, err := e.repo(n)
					if err != nil {
						return err
					}
					expectedDir, expectedBranch := e.nodePaths(n)
					if samePath(dir, expectedDir) && b == expectedBranch && (exists(dir) || hasBranch(r.Path, b)) {
						if err := e.validateManagedBranch(r, b); err != nil {
							return err
						}
						if exists(dir) {
							if err := e.validateCheckout(r, dir, b); err != nil {
								return err
							}
						}
						if err := removeWorktree(r.Path, dir, b, true); err != nil {
							return err
						}
					}
				} else if filepath.Dir(dir) == filepath.Join(e.project, ".worktrees") {
					_ = removeWorktree(e.project, dir, b, true)
				}
			}
			if n.Status != "closed" {
				if err := e.ledger.close(n.ID, "burned: "+reason, true); err != nil {
					return err
				}
			}
		}
		decisions, err := e.ledger.list("", "hv:decision")
		if err != nil {
			return err
		}
		for _, d := range decisions {
			full, err := e.ledger.show(d.ID)
			if err != nil {
				return err
			}
			if slices.Contains(ids, full.get("from")) {
				if err := e.ledger.close(d.ID, "burned: "+reason, true); err != nil {
					return err
				}
			}
		}
		if err := e.ledger.update(id, change{labels: []string{"hv:burned"}, note: "BURNED " + reason}); err != nil {
			return err
		}
		slices.Sort(ids)
		return e.say(Data{"burned": ids, "need_open": root(id)})
	})
}
