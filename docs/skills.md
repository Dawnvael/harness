# Skill catalog

`hv/.agents/skills/` is the single source for all 36 skills:

| Category | Count | Origin | Model invocation |
|---|---|---|---|
| Personal collaboration (`collab*`) | 3 | hv | User-facing sessions, independent of the hv workflow |
| Task entry (`hv-mode`) | 1 | hv | No (`disable-model-invocation: true`); invoke explicitly |
| hv role and workflow skills (`hv-*`, excluding `hv-mode`) | 7 | hv | Available through the plugin or user installation |
| Principles (`principle-*`) | 24 | pstack, MIT; see `.agents/LICENSE-pstack` | No (`disable-model-invocation: true`); read by path |
| Checklist (`benchmark-checklist`) | 1 | pstack | No; read by path |

Keep this catalog in sync with the skill files. When adding or removing a skill, update this page and run `go test ./...`. See the [user guide](guide.md).

## 1. How skills are used

| Stage | Mechanism |
|---|---|
| Loading | `hv` starts Claude Code with `--plugin-dir <extracted-bundled-plugin>`. Use `hv install-skills <directory>` to install skills for a regular agent session. |
| Assignment | The conductor writes `AGENT.md` with absolute paths to required skills: the role skill, `hv-principles`, and the required principles. Owners also see `hv-staff`. |
| Initial message | "Read brief.md and follow hv-<role>. Use persona X." |
| Principles | A principle is enforced by code, assigned by a role or persona, or selected by the agent from the index. |
| Other tools | Any agent can read a skill by absolute path. `hv link-skills <directory>` can link skills into the skill directories of tools such as Codex and Cursor. |

### Personal collaboration (3)

Install [collab-init](../.agents/skills/collab-init/SKILL.md), [collab](../.agents/skills/collab/SKILL.md), and [collab-maintain](../.agents/skills/collab-maintain/SKILL.md) as user-level skills. They apply the user's manual in ordinary conversations and do not require `hv-workflow`. See [personal collaboration](collaboration.md) for discovery and file scope.

## 2. hv workflow skills (7)

Use [`/hv-mode`](../.agents/skills/hv-mode/SKILL.md) when you have a task but have not chosen a workflow. It briefly states the goal and the first useful step. Ordinary investigation and focused, locally verifiable edits stay in the current session without `hv init`. If the task needs independent verification, staged acceptance, or coordinated changes across repositories, the explicit invocation authorizes an Epic and routine dispatch for that task. Status requests remain read-only, and existing approval gates still apply.

`hv-workflow` is the starting point once you want to use hv or pick up an existing Epic. The remaining workflow skills load by role.

### Overview

| Skill | Who uses it | When | Purpose |
|---|---|---|---|
| [hv-workflow](../.agents/skills/hv-workflow/SKILL.md) | Agent in the current user session | When the user requests hv collaboration or work on an existing hv node | Turn conversational requests and authorized decisions into hv commands. |
| [hv-owner](../.agents/skills/hv-owner/SKILL.md) | Owner | Throughout the run | Size work, choose a playbook, staff and dispatch child nodes, accept, review, merge, and report. **Owners use the same skill at every level.** |
| [hv-staff](../.agents/skills/hv-staff/SKILL.md) | Owner | Before each `hv expand` | Select personas based on each step's risk or define requirement-local personas, then write `team.toml`. |
| [hv-planner](../.agents/skills/hv-planner/SKILL.md) | Planner | Claim step | Write a checkable claim about steps, sequencing, data source, scope, and data shape. Read only and cite source code or the original request. |
| [hv-checker](../.agents/skills/hv-checker/SKILL.md) | Checker | Check and review steps | Check the claim independently before implementation; then review the full diff for uncovered changes. |
| [hv-worker](../.agents/skills/hv-worker/SKILL.md) | Worker | Implementation step | Stay within the checked scope, commit in a dedicated worktree, and supply proof the conductor can rerun. |
| [hv-principles](../.agents/skills/hv-principles/SKILL.md) | All agents | When selecting a principle | Index 24 principles and show when to use them, which roles require them, and which the conductor enforces. |

### How they work together in a slice

```mermaid
flowchart LR
  O["hv-owner<br/>Classify as unit"] --> S["hv-staff<br/>Select personas and write team.toml"]
  S --> E["hv expand slice"]
  E --> P["hv-planner<br/>Make a claim"]
  P --> C["hv-checker<br/>Check the claim"]
  C --> W["hv-worker<br/>Implement and commit"]
  W --> R["hv-checker<br/>Review the diff"]
  R --> M["hv-owner<br/>Accept, merge, and report"]
  I["hv-principles<br/>Principle index"] -. Consult as needed .-> P & C & W & O
```

A larger node (`run` or `program`) can have child owners. Each repeats the same process, which is how decomposition recurses.

### Skill details

**hv-owner**

- Read `AGENT.md`, standing rules, and the brief. If the root's framing is missing, state and freeze the requirement and data statements with `hv frame`.
- Size the work: a `unit` fits one slice; a `run` is one requirement in one repository that should fit a day, so pick a run playbook rather than coding directly; a `program` spans repositories or days and calls for child owners.
- Choose `slice`, `feature`, `bugfix`, `data-change`, or `spike`, or write a custom playbook in the home directory. Include `--reason` on every expansion.
- Dispatch children, wait with `hv wait`, check their submissions with `hv receipt`, and open required material before `hv accept`. Review before merging after success. On exit 2 for a post-implementation `conflict` with unchanged meaning, return it with `hv rework` while the worker is accepted, unmerged, and the review can be retried; otherwise retry or discard. On exit 3, replan after a merge conflict. On exit 4, another step may run while a decision, evidence issue, or stale framing is resolved.
- A unit owner may `hv take` the implementation step, but another agent still makes the claim, checks it, and reviews the diff.
- Run overall proof once child work is integrated, then report. The root owner runs `hv retro` before reporting and puts suggestions under `proposals/`.
- Manage only direct children, use `hv ask` for irreversible actions, and do not use Claude Code's built-in subagents for hv work.

**hv-staff**

- Identify the main risks: sequencing, data framing, performance, concurrency, or root cause.
- `hv personas` shows libraries in precedence order: requirement, project, global.
- Use `data-steward` or `schema-checker` for data framing, `sequence-analyst` for sequencing, `migration-worker` for migrations, `test-first-worker` for bugs, `perf-analyst` for performance, `integrator` for integration, and `diff-reviewer` for reviews.
- Do not assign a persona where there is no clear risk. Define a requirement-local persona if the library has no fit; it can only tighten constraints, which the conductor checks.
- Write `team.toml` and run `hv expand --team`. Use `hv add --persona` to add a later step with a specialization.

**hv-planner**

- Read only. Write `claim.md` in the home directory: steps, before-and-after sequencing, source of truth, scope of impact, and data shape. Cite `file:line` or the original request for each point.
- If the evidence already exists, report `VERIFIED` with `file:line`. If the code is not there yet, report `hypothesis` and provide a `ran:` command.
- If the claim changes either frozen statement, use `--meaning "need: …"` or `"data: …"` to pause for a human decision.

**hv-checker**

- **Pre-implementation check:** Take the claim and citations, not the planner's reasoning, and verify them against the code. Run what can be run; ask why a measured number is not twice as large. Check both frozen statements even if the planner reported `unchanged`.
- **Diff review:** Where the brief includes a review scope, inspect the full diff and the proof script. Check for changes outside the verified scope, changes the proof misses, or undeclared changes to sequencing or data sources. Record each defect as a trigger, the expected behavior, and the observed result. On a later attempt, recheck that counterexample against the new implementation.
- **Verdicts:** `VERIFIED`, `conflict`, or `INCONCLUSIVE`. Persona-specific guidance takes precedence over generic skill guidance.

**hv-worker**

- Stay within the checked scope. Report `NOT VERIFIED` when work must extend beyond it so the parent can decide. If the brief contains a review counterexample, reproduce and fix it on the retained implementation, with a proof that distinguishes the old behavior.
- Decide the data shape first. Make state changes rerunnable, work in small steps, and test observable behavior.
- Proof commands do not use a shell, push, merge, or delete. Write and commit a script for a multi-step check, then use `ran: ./scripts/…`.
- Use `hv ask` for irreversible operations.

**hv-principles**

- The index explains when to use each of the 24 principles across core, architecture, verification, delegation, and meta rules.
- It lists required principles by role and the rules the conductor already enforces.
- Report each principle and the decision it changed in `--principles "principle → decision"`.

## 3. Principle skills (24)

**How to read these tables:**

- **Role:** Required for agents of the listed role and named in their `AGENT.md`.
- **Persona:** Added only when the persona is selected.
- **Named by:** Mentioned explicitly in a playbook or hv skill.
- **Enforced:** A violation is rejected even if the agent has not read the principle.

### Core (10)

| Principle | Purpose | When | Role | Persona | Named by | Enforced |
|---|---|---|---|---|---|---|
| [laziness-protocol](../.agents/skills/principle-laziness-protocol/SKILL.md) | Prefer removing code and making a smaller change | Refactoring, assessing a diff, or considering a new abstraction | worker | — | — | — |
| [foundational-thinking](../.agents/skills/principle-foundational-thinking/SKILL.md) | Start with the data structure and scaffolding | Before writing logic | planner | — | — | — |
| [redesign-from-first-principles](../.agents/skills/principle-redesign-from-first-principles/SKILL.md) | Design as if this requirement had existed from day one | Adding a requirement to an existing design | — | sequence-analyst | — | — |
| [attack-the-premise](../.agents/skills/principle-attack-the-premise/SKILL.md) | Verify a premise after two failures under it | Two fixes get stuck at the same boundary | owner, checker | — | hv-owner | Mark exhausted after two failures |
| [subtract-before-you-add](../.agents/skills/principle-subtract-before-you-add/SKILL.md) | Remove dead code before adding more | Sequencing additions or refactors | — | test-first-worker | — | — |
| [minimize-reader-load](../.agents/skills/principle-minimize-reader-load/SKILL.md) | Reduce indirection and hidden state the reader must track | Reviewing or reorganizing hard-to-follow code | — | diff-reviewer, sequence-analyst | — | — |
| [outcome-oriented-execution](../.agents/skills/principle-outcome-oriented-execution/SKILL.md) | Move toward the target without disposable compatibility code | Multi-stage rewrites or migrations | — | migration-worker | — | — |
| [experience-first](../.agents/skills/principle-experience-first/SKILL.md) | Prioritize user experience over convenience of implementation | Product, UX, or feature-scope trade-offs | — | — | — | — |
| [exhaust-the-design-space](../.agents/skills/principle-exhaust-the-design-space/SKILL.md) | Compare two or three prototypes where there is no precedent | Novel design decisions | — | perf-analyst | — | — |
| [build-the-lever](../.agents/skills/principle-build-the-lever/SKILL.md) | Provide scripts that reviewers can run to do or verify the work | Nontrivial work | owner | migration-worker | — | Proof is a rerunnable command or code location |

### Architecture (6)

| Principle | Purpose | When | Role | Persona | Named by | Enforced |
|---|---|---|---|---|---|---|
| [model-the-domain](../.agents/skills/principle-model-the-domain/SKILL.md) | Represent the domain with state machines, registries, or types rather than scattered conditionals | Stateful or branch-heavy logic | planner | — | feature, hv-planner | — |
| [boundary-discipline](../.agents/skills/principle-boundary-discipline/SKILL.md) | Validate at the boundary and keep domain logic pure | Validation, error handling, or adapters | planner | schema-checker | — | — |
| [type-system-discipline](../.agents/skills/principle-type-system-discipline/SKILL.md) | Make invalid states unrepresentable and parse external data at the boundary | Designing types or writing statically typed code | — | schema-checker, data-steward | — | — |
| [make-operations-idempotent](../.agents/skills/principle-make-operations-idempotent/SKILL.md) | Converge on the same outcome after a retry or crash | Operations that may be interrupted or retried | worker | data-steward | data-change, hv-worker | A repeated dispatch reuses an existing worktree |
| [migrate-callers-then-delete-legacy-apis](../.agents/skills/principle-migrate-callers-then-delete-legacy-apis/SKILL.md) | Migrate callers and delete the old API together | Introducing a new internal API | — | integrator | — | — |
| [separate-before-serializing-shared-state](../.agents/skills/principle-separate-before-serializing-shared-state/SKILL.md) | Remove shared writes before considering locks | Multiple writers share a resource | owner, worker | — | — | Dedicated code worktrees and serialized conductor writes |

### Verification (5)

| Principle | Purpose | When | Role | Persona | Named by | Enforced |
|---|---|---|---|---|---|---|
| [prove-it-works](../.agents/skills/principle-prove-it-works/SKILL.md) | Check the actual output instead of a proxy or self-report | Before claiming completion | checker | — | hv-checker | The conductor runs or checks the proof |
| [fix-root-causes](../.agents/skills/principle-fix-root-causes/SKILL.md) | Trace the first error and fix it there | Debugging | — | test-first-worker, diff-reviewer | bugfix | — |
| [sequence-verifiable-units](../.agents/skills/principle-sequence-verifiable-units/SKILL.md) | Use small, individually verifiable units and check each before moving on | Multi-step work and commit sequencing | owner, worker | — | hv-worker | Unaccepted prerequisites block dispatch |
| [test-behavior-not-implementation](../.agents/skills/principle-test-behavior-not-implementation/SKILL.md) | Assert what users can observe | Writing, changing, or retaining tests | worker | — | hv-worker | — |
| [explain-the-number](../.agents/skills/principle-explain-the-number/SKILL.md) | Find the limiting factor and rule out incorrect measurement | Before trusting or reporting a measurement | checker | data-steward | data-change, hv-checker | — |

### Delegation (2)

| Principle | Purpose | When | Role | Persona | Named by | Enforced |
|---|---|---|---|---|---|---|
| [guard-the-context-window](../.agents/skills/principle-guard-the-context-window/SKILL.md) | Delegate bulky content and keep summaries and references in the main thread | Context is running low | owner | — | — | Keep long content in files and reference it |
| [never-block-on-the-human](../.agents/skills/principle-never-block-on-the-human/SKILL.md) | Do reversible work before reporting it | Considering whether to ask about a reversible action | owner | — | — | Standing rules still require asking about framing changes and irreversible actions |

### Meta rule (1)

| Principle | Purpose | When | Role | Persona | Named by | Enforced |
|---|---|---|---|---|---|---|
| [encode-lessons-in-structure](../.agents/skills/principle-encode-lessons-in-structure/SKILL.md) | Turn a repeated correction into a script, check, or rule | Spotting repeated instructions or corrections | — | integrator | — | The conductor itself applies this principle |

### Checklist (1)

| Skill | Purpose | When | Who uses it |
|---|---|---|---|
| [benchmark-checklist](../.agents/skills/benchmark-checklist/SKILL.md) | Check bottlenecks, tuning, limits, errors, repeatability, relevance to the full workload, and whether the work happened | Running benchmarks or reporting improvements or regressions | Referenced by `explain-the-number` for performance figures and by `perf-analyst` |

## 4. Coverage

| Assignment path | Count | Notes |
|---|---|---|
| Required by at least one role | 14 | Every agent of the role sees it in `AGENT.md`. |
| Added only by a persona | 9 | `redesign-from-first-principles`, `subtract-before-you-add`, `minimize-reader-load`, `outcome-oriented-execution`, `exhaust-the-design-space`, `type-system-discipline`, `migrate-callers-then-delete-legacy-apis`, `fix-root-causes`, `encode-lessons-in-structure` |
| Not assigned | 1 | `experience-first` is available through the index. It focuses on product and UX trade-offs rather than backend work. |

## 5. Maintaining skills

| What to change | Where | Notes |
|---|---|---|
| A role's process | `.agents/skills/hv-<role>/SKILL.md` | Put mechanically checkable rules in the conductor rather than prose. |
| A principle | `.agents/skills/principle-*/SKILL.md` | Retain the pstack attribution at the top. |
| A required principle for a role | `principles` in `roles/<role>.toml` | Changes all agents of that role. |
| A principle for a specialization only | The persona's `principles` | See [Roles and personas](guide.md#9-roles-and-personas). |
| A new skill | Create `.agents/skills/<name>/SKILL.md` with `name` and `description` frontmatter. | Run `claude plugin validate .agents`, update this catalog, and run `go test ./...`. |
| Discovery by another tool | `hv link-skills <directory>` | By default links `hv-*` only. Add `--all` to include principles. |
