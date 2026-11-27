# hv: architecture for the team and AI agents

This document establishes shared terminology and module boundaries based on the current implementation. See the [user guide](guide.md) for CLI details and the [observer API](observer-api.md) for read-only interfaces.

## The one-sentence definition

**`hv` is a local collaboration tool for breaking down development work, delegating it to agents, and verifying the results at every level. Agents decide how to do the work, `hv` checks whether it can proceed, and the human decides which changes to authorize.**

It is neither a new model runtime nor an automatic scheduler. Users stay in their current agent session. Root and child owners invoke `hv` to progress the workflow, each managing only their direct children. The Go CLI enforces rules and executes actions; it does not select an approach for the owner or dispatch ready nodes automatically. pstack supplies engineering principles and practices. `hv` turns some of them into dependency, proof, review, and merge guards, but does not enforce every principle in code.

## Shared terminology

| Term | Meaning in hv | Not the same as |
|---|---|---|
| **Epic / requirement** | A Beads `epic`, which is also the root owner node. It holds the requirement statement, the data statement, and their revision. | A Space, Git branch, or chat session |
| **Node / step** | A unit of work in the ledger, with a stable ID, role, scope, and proof requirement. It may have children. | A running agent |
| **Attempt** | A run registered when a node is dispatched with `spawn` or assigned with `take`. It has an ID, sequence number, and framing revision. Redispatch changes the attempt, not the node. | A terminal address or model session ID. `take` starts no new terminal. |
| **Role / persona** | A role sets baseline responsibilities and permissions (`owner`, `planner`, `checker`, `worker`). A persona adds specialization and can only tighten the role's constraints. | A playbook step or a separate security principal |
| **Playbook / skill / policy** | A playbook defines steps, dependencies, roles, and proof types. Skills guide agent judgment. Policy sets budgets and rules enforced by the CLI. | An automatically executed script. The TOML uses the Beads Formula format, but `hv` expands it into Tasks; Beads Molecule does not run it. |
| **Submission / acceptance / integration / release** | The agent registers a claim for the current attempt; the parent owner initiates an independent check; changes merge into the parent's branch; the human separately authorizes release. | Four interchangeable ways of saying "done." `VERIFIED` is the agent's verdict, and integration into a parent does not merge to the main branch. |

## Module responsibilities and sources of truth

| Module | What it owns | What it does not do |
|---|---|---|
| **`hv`: conductor** | Handles `expand`, `spawn`, `report`, `accept`, `merge`, and related actions; checks parent-child authority, dependencies, budgets, framing, and evidence. Defaults: depth 3, at most 3 live child agents per parent and 6 live agents per project, and exhaustion after 2 failed acceptances. | Make engineering decisions on behalf of agents or approve deployment automatically |
| **Beads: work ledger** | Project Epics, Tasks, dependencies, human decisions, current attempts, submissions, and acceptance records. New submissions record proof types and artifact fingerprints, not report bodies, raw proof commands, or complete logs. | Schedule terminals, act as a message queue or report archive, or enforce enterprise access controls |
| **herdr-core (`hc`): runtime** | Starts terminals, retains output, and reports liveness and actual terminal parentage. `hc send` wakes agents; `hv wait` waits for events. | Decide whether a report was submitted or accepted |
| **Herdr Space: desktop grouping** | An Epic can bind to an existing Space on the current core. Newly dispatched terminals for that requirement get a `herdr.space` label. Bindings are keyed by project, Epic, and persistent core ID in `.harness/spaces.json`. | Change task permissions or the core's `parent` field, create Spaces automatically, or move running terminals. Dispatch can continue in the background if the binding is unavailable. |
| **Git: code and integration** | Branches, worktrees, commits, and actual merges. Code-writing child nodes usually have their own worktree; `take` reuses the parent's. | Provide filesystem isolation or make a commit equivalent to acceptance |
| **`.harness/`: local context and artifacts** | Identity, briefs, terminal mappings, per-attempt `report.md` and `proof.json`, and node-level `proof.log`. | Turn the mere presence of a file into a submission, or let log text determine ledger state |
| **`hv serve`: observer** | Combines ledger data, optional `hc` liveness observations, and explicitly enabled artifact excerpts in a read-only UI. | Dispatch, approve, accept, or merge work, or act as an event store |

**Do not confuse the relationships.** Beads parentage tells you who owns the work. `blocks` specifies a dependency, not ownership. The core's `parent` tells you which terminal launched another. A Space is only a display grouping. Terminals for one Epic can live in the same Space, but closing that Space ends the terminals, not the Epic. Terminal parentage can also differ from the task tree depending on whether the root owner was launched from within the core.

## How a slice runs

Suppose the requirement is "Allow one coupon per checkout" and the data statement is "The `coupons` table is authoritative." The root owner freezes both. Small tasks use `slice`. A larger `feature` starts with design and design verification, then completes one high-risk unit before adding more. Built-in playbooks also include `bugfix`, `data-change`, and `spike`.

1. **Record and dispatch.** `hv need` creates the root Epic. The owner selects a playbook and `hv expand` creates the tasks and dependencies. `hv spawn` registers an attempt, prepares its brief, and hands off startup to `hc`. A `slice` runs in sequence: planner makes a claim, checker verifies it independently, worker implements it, and checker reviews the diff.
2. **Submit and notify.** The child agent calls `hv report`. `hv` saves the attempt's materials first and registers the structured submission next. It attempts notification only after registration succeeds. The notification points the parent owner to the node and attempt, not the report body. When the owner wakes, they read `hv receipt <node>` and use `--material` for required source text. The ledger is available even if the notification was missed, and an old notification cannot make an old report current again.
3. **Accept and hand off.** `hv accept` checks the current submission, framing, and blockers, then runs a command or verifies a source line reference. New attempts get raw proof from `proof.json` and check its fingerprint rather than parsing a command from Markdown. A `hypothesis` is still unverified. At dispatch, the brief follows explicit same-level dependencies, including transitive ones, to hand off accepted outputs under the current framing. It does not concatenate every closed sibling report. Missing required planner or checker material blocks progress; supplementary worker prose is not needed to run the proof.
4. **Review and integrate.** A passing worker proof does not show that it covered every change. The independent `slice` reviewer examines the full diff and the proof script. For current records, `hv merge` compares the candidate SHA with the accepted SHA and any declared review, then integrates it into the parent's branch. Root acceptance confirms local delivery; it does not automatically push, merge to the main branch, or close the Epic.
5. **Distinguish framing changes, failures, and unavailable materials.** A proposed framing change creates a human decision and blocks the node. Once a new framing is adopted, an old attempt cannot pass under the old one. Only an actual acceptance failure increases the failure count. Missing required materials, a stale framing, or worktree changes during verification pause the attempt without marking it as successful or counting it as an agent failure.

## How people and agents read the same state

- **Where is the work stuck?** Use `hv tree`, `hv inbox`, or the work map to check dependencies, decisions, and reviews.
- **Was it submitted, and which attempt was accepted?** Use `hv receipt` or node detail. The UI does not open report or proof logs by default; enable excerpts to read content on demand.
- **Where is the agent running?** Use `hv inspect`, `hc` on the same core, or the bound Space. Being offline is a runtime fact only. If it cannot be checked, report it as unknown.
- **What changed, and what was actually proved?** Read the Git diff, the verified commit, and the accessible evidence. Do not substitute a summary, a stale log, or a colored badge for proof.

For example, "Attempt 2 submitted, awaiting acceptance, agent offline, report text unavailable" is a valid combination. The UI is not a completion percentage and does not promise to reconstruct history from polling or older files.

## Current guarantees and limits

- **Workflow guards are not security isolation.** `.harness/lock` serializes `hv` writes, but Beads, Git, the core, and files do not share a transaction. `HV_BEAD` is a convention between processes running under the same account. Proof command restrictions are not a sandbox; review still needs to examine script behavior and coverage.
- **Enterprise encryption: fewer file dependencies, not a workaround.** Beads must be approved for the metadata it holds, and required report text, proof inputs, source, and audit logs still need an authorized path. Do not claim the full workflow works on a managed device before testing it there.
- **Tests verify orchestration, not every host behavior.** Integration tests use real Git, Beads, and `hc` with a Go fake agent. Full interactive Claude Code behavior, Herdr's desktop tab layout, and enterprise-encrypted terminals still need separate checks. Existing Space bindings and grouping in the core do not mean the desktop layout has been validated.
- **Distinguish new and legacy records when upgrading.** Old reports and acceptance records remain available for reference; redispatch unaccepted legacy work and recheck required upstream artifacts from an older format or framing. There is no automatic migration of old evidence, complete attempt timeline, or cross-project scheduler.

**Default rule for AI agents: identify the Epic, node, and attempt first; then consult the authoritative source. Keep the agent's claim, actual acceptance, and integration separate. If the source cannot establish a status, say it is unknown rather than filling it in.**
