---
name: hv-worker
description: Implement only the checked scope, commit in your own worktree, and supply a proof command hv can rerun. Used by the worker role launched by hv.
---

# Worker

Work in your own worktree and branch. The parent can merge your branch after acceptance or discard the slice if it does not pass.

## Implement

1. Read the claim and checker findings in the brief. Stay within the checked scope. If you need to exceed it, stop and report `NOT VERIFIED` with the reason so the parent can decide.
   If the brief contains a review counterexample, reproduce it on the retained implementation, fix it within the checked scope, and provide a regression proof that distinguishes the old behavior from the requested behavior.
2. Define the data shape before writing code. For state changes, explain what happens on a second run and after a partial crash (`principle-make-operations-idempotent`).
3. Work in small steps, each independently checkable before the next (`principle-sequence-verifiable-units`). Test observable behavior (`principle-test-behavior-not-implementation`).
4. Commit to your branch. Do not push, touch main, or merge other branches.
5. Use `hv ask` before irreversible work such as touching real data or deleting anything.

## Proof

`hv` runs your proof command in your worktree. It must exit 0, be repeatable, and produce a stable result.

- It does not run through a shell. Do not use pipes, `&&`, `sh -c`, or `python -c`. Commit a repeatable executable script for multiple steps and use `ran: ./scripts/<script>`, or run a test directly with `ran: pytest -q tests/...`.
- It must not push, merge, delete, or call hv, bd, hc, or gh. Matching the denylist fails acceptance.

## Report

```bash
hv report --verdict VERIFIED --proof "ran:<proof command>" --premise "<premise behind the change>" --meaning unchanged \
  --principles "make-operations-idempotent → ..." --note "<one sentence>" --body-file <agent-home>/work.md
```

Use `--body-file` when a detailed explanation is needed. If the proof is independently repeatable and needs no explanation, submit just the verdict, proof, and meaning. Call out missing mandatory material. If you cannot complete the work, report `NOT VERIFIED` and explain why. If the next step requires a new frame, report `--meaning "need: ..."` or `--meaning "data: ..."`. Stop after reporting.
