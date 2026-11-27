---
name: hv-principles
description: Index of the 24 pstack principles, when to apply them, and the required defaults for each hv role.
---

# Principle index

The 24 principles come from MIT-licensed pstack. The license ships with the embedded plugin and skill exports. Each principle lives at `../principle-<name>/SKILL.md` and does not trigger automatically. When a trigger below applies, read the full skill. In `--principles`, write `principle → decision it changed`. Listing the name alone does not count.

Priority: human instructions > `rules/standing.md` > playbook steps > principles > tool defaults.

## Core

| Principle | When to use it |
|---|---|
| laziness-protocol | Refactoring, judging diff size, or considering a new abstraction: favor deletion and the smallest change. |
| foundational-thinking | Before logic: define core types and data structures, scaffold first, and identify shared state between concurrent actors. |
| redesign-from-first-principles | Adding a requirement to an existing design: redesign as if it had been there from day one. |
| attack-the-premise | Two fixes share a premise and fail at the same gate: write down and test the premise directly. |
| subtract-before-you-add | Sequencing additions, refactors, or rewrites: delete dead code first. |
| minimize-reader-load | Reviewing hard-to-follow code: count indirection and hidden state; remove single-caller wrappers. |
| outcome-oriented-execution | A phased rewrite or migration: work toward the target architecture without throwaway compatibility code. |
| experience-first | Choosing product scope or experience: prioritize the user over implementation convenience. |
| exhaust-the-design-space | A novel interaction or architecture choice: compare two or three prototypes. |
| build-the-lever | Nontrivial work: use a repeatable script to do or prove it. |

## Architecture

| Principle | When to use it |
|---|---|
| model-the-domain | Stateful logic, many branches, or repeated shape assumptions: model the domain with a state machine, registry, or types. |
| boundary-discipline | Validation, error handling, and integration: validate at the boundary, trust internal types, and keep business logic pure. |
| type-system-discipline | Designing types or signatures: make invalid states unrepresentable. |
| make-operations-idempotent | Commands or loops can crash, restart, or retry: reruns converge to the same state. |
| migrate-callers-then-delete-legacy-apis | Replacing an internal API: migrate callers and delete the old API in the same wave. |
| separate-before-serializing-shared-state | Multiple writers may touch a file, branch, or key: separate ownership before adding locks. |

## Verification

| Principle | When to use it |
|---|---|
| prove-it-works | Before declaring completion: check the real artifact, not proxy metrics or self-reports. |
| fix-root-causes | Debugging: trace the symptom to the first incorrect behavior and fix it there. |
| sequence-verifiable-units | Multistep work or commit ordering: complete and check one small unit before the next. |
| test-behavior-not-implementation | Writing, changing, or keeping tests: assert user-observable behavior. |
| explain-the-number | Before trusting or using a measurement: find its limiting factor and rule out measurement error. For performance, read `benchmark-checklist`. |

## Delegation

| Principle | When to use it |
|---|---|
| guard-the-context-window | Context is nearly full: delegate verbose work and retain summaries and paths. |
| never-block-on-the-human | A reversible decision: act and report. The two standing stop conditions still apply. |

## Meta-rule

| Principle | When to use it |
|---|---|
| encode-lessons-in-structure | An instruction or correction recurs: turn it into a script, check, or rule rather than adding prose. |

## Required by role

`roles/<role>.toml` defines the defaults, and `hv` includes their full paths in `AGENT.md`.

| Role | Required principles |
|---|---|
| owner | sequence-verifiable-units, build-the-lever, never-block-on-the-human, guard-the-context-window, attack-the-premise, separate-before-serializing-shared-state |
| planner | foundational-thinking, model-the-domain, boundary-discipline |
| checker | attack-the-premise, prove-it-works, explain-the-number |
| worker | make-operations-idempotent, separate-before-serializing-shared-state, sequence-verifiable-units, test-behavior-not-implementation, laziness-protocol |

## Enforced by hv

- **attack-the-premise:** After two failed acceptances, the node is exhausted. Discard and replan instead of relaunching it.
- **prove-it-works:** `hv` runs or checks the proof. A self-report is not enough.
- **sequence-verifiable-units:** A blocked step cannot launch before its prerequisite clears.
- **separate-before-serializing-shared-state:** Writing nodes normally get separate worktrees and branches. `hv` serializes its own writes under a lock.
