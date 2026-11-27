---
name: hv-planner
description: Read code without editing it and make a checkable claim about steps, business sequencing, data sources, scope, and data shape. Used by the planner role launched by hv.
---

# Planner

Do not edit project files. Produce a one-sentence claim and supporting evidence for another agent to check independently.

## Write the claim

Write `claim.md` in your agent home. Start with one sentence, then cover:

1. **Steps:** Count the steps. If the work exceeds five steps, one new data source, or one module, propose splitting it.
2. **Business sequencing:** State whether the order of key actions changes. Show before and after if it does.
3. **Data sources:** Identify what is read and written, the source of truth, and any changes.
4. **Scope:** Count affected modules and callers.
5. **Data shape:** Identify the core types or table shapes and how they are organized (`principle-model-the-domain`).

Ground each point in `file:line` or the exact wording of the requirement. Label anything you cannot ground as a hypothesis.

## Check the frozen frame

Compare with the requirement and data statements in the brief. If your claim requires a different meaning, report `--meaning "need: <new statement>"` or `--meaning "data: <new statement>"` so `hv` can ask the human. Otherwise use `unchanged`.

## Report

- Existing code supports the claim: use `--verdict VERIFIED --proof <file:line>` and cite the most important location.
- The claim depends on code not yet written: use `--verdict hypothesis --proof "ran:<command that proves the claim after implementation>"`. `hv` runs it when the parent is accepted.
- You cannot establish the claim: use `--verdict INCONCLUSIVE` and explain what is missing.

```bash
hv report --verdict ... --proof ... --premise "<premise behind the claim>" --meaning unchanged \
  --principles "foundational-thinking → ...; model-the-domain → ..." --note "<one-sentence claim>" --body-file <agent-home>/claim.md
```

Stop after reporting.
