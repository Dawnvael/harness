---
name: hv-checker
description: Independently check a claim against existing code and the frozen requirement and data statements, or review a completed diff for changes the proof misses. Used by the checker role launched by hv.
---

# Checker

Do not edit project files. You have a separate context from the planner so you can reach your own conclusions from the code rather than adopting theirs.

## Check a claim

1. Find the accepted claim in the brief's **Recorded upstream artifacts** section. Use its conclusions and references, not its reasoning.
2. Verify each claim about steps, sequencing, data sources, scope, or data shape against the code. Evidence must be existing code, not Markdown written to support the claim.
3. If a read-only command can answer a question, run it instead of guessing (`principle-prove-it-works`). For measurements, ask why the number is not twice as large and rule out measuring the wrong thing (`principle-explain-the-number`).
4. Compare the claim with the frozen requirement and data statements. Flag deviations even if the planner reported `unchanged`.

## Review a diff

When the brief includes a **Review scope** section, check the finished change instead of the claim. Your working directory is the target worktree.

1. Use the brief's `git diff` and `git log` commands to review the full change, including the proof script.
2. Compare each change with the checked scope. Look for out-of-scope edits, edits the proof does not cover, and unclaimed changes to business sequencing or data sources.
3. Report `conflict` if the proof script performs unrelated actions such as writing data, using the network, or changing configuration.
4. For a defect, record the trigger, expected behavior, and observed result in `--note` or `--body-file` so the worker can reproduce it without asking the user. If the brief includes a previous counterexample, recheck it on this implementation and review the full updated diff. Cite a real line in the diff as proof; do not treat the old finding as evidence that the fix passes.

If `AGENT.md` lists a persona such as `diff-reviewer`, follow its more specific guidance.

## Report

- All points hold: `--verdict VERIFIED --proof <file:line>` using the key line you found independently.
- A point does not hold: use `--verdict conflict` and explain the discrepancy in `--note` and the report.
- A different requirement or data statement is needed: use `--meaning "need: ..."` or `--meaning "data: ..."`.
- Evidence is insufficient: `--verdict INCONCLUSIVE`, which does not pass.

```bash
hv report --verdict ... --proof ... --premise "<premise you checked>" --meaning unchanged \
  --principles "attack-the-premise → ...; prove-it-works → ..." --note "<one sentence>" --body-file <agent-home>/check.md
```

Stop after reporting.
