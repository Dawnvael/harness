# hv user guide

`hv` is a personal vibe-coding framework. You talk to the agent in your current session rather than running commands yourself. That agent invokes `hv` to organize a recursive team:

- An owner breaks a requirement into child nodes with a playbook and selects relevant expertise for each step.
- If a child is still too large, its own owner breaks it down further.
- The parent checks the result at each level. The conductor runs the proof rather than taking an agent's claim of completion at face value.
- The team asks you to decide when it needs to change the requirement or data framing, take an irreversible action, or obtain separate authorization for delivery or promotion.

This guide explains what each module does, why it exists, and how to use it. See [Architecture and context handoff](architecture.md) for state ownership and evidence boundaries.

## Contents

1. [Design principles](#1-design-principles)
2. [Architecture overview](#2-architecture-overview)
3. [Prerequisites](#3-prerequisites)
4. [A complete requirement workflow](#4-a-complete-requirement-workflow)
5. [The hv conductor](#5-the-hv-conductor)
6. [The Beads ledger](#6-the-beads-ledger)
7. [The herdr-core runtime](#7-the-herdr-core-runtime)
8. [Worktree isolation and directories](#8-worktree-isolation-and-directories)
9. [Roles and personas](#9-roles-and-personas)
10. [Playbooks](#10-playbooks)
11. [Skills, standing rules, and principles](#11-skills-standing-rules-and-principles)
12. [Reports, proof, and acceptance](#12-reports-proof-and-acceptance)
13. [Human decisions and security boundaries](#13-human-decisions-and-security-boundaries)
14. [Workflow evolution](#14-workflow-evolution)
15. [Example requests](#15-example-requests)
16. [Configuration reference](#16-configuration-reference)
17. [Tests](#17-tests)
18. [Known limits and open validation](#18-known-limits-and-open-validation)

## 1. Design principles

| Principle | Meaning | Where it applies |
|---|---|---|
| **Flexible workflow, fixed human gates** | Build the workflow and team for each requirement, but agents cannot change when human input is required. | Playbooks and personas are configurable. The conductor gates `MEANING` changes and irreversible actions reported to it. |
| **Recursive decomposition** | Split large work until it fits one slice. Every owner uses the same skill. | `hv-owner`, `hv expand`, and the depth limit |
| **Agents decide, the conductor executes** | Agents choose the decomposition, process, and code. Deterministic code records structure, launches agents, runs proof, and closes nodes. | Agents use `hv` to change the work structure. |
| **Authors do not verify their own work** | Separate claim, check, implementation, and review. The conductor runs proof. | The four roles, four `slice` steps, and `hv accept` |
| **Manage direct children only** | Each owner advances their own children, not descendants at other levels. There is no always-on supervisor. | Management commands check the caller's relationship to the target. |
| **Keep state at its source** | Beads holds the work graph, herdr-core holds live agents, Git worktrees hold code, and node home directories hold artifacts. | Sections 6–8 |
| **Fixed roles, extensible personas** | Roles define permissions and protocols. Personas add expertise without relaxing restrictions. | `personas/`, `hv-staff`, and persona validation |
| **Human approval for promotion** | Agents suggest changes. Promotion requires authorization and leaves a version record. | `hv retro` and `hv promote` |
| **One source per skill** | Maintain skills under `.agents/skills/`; refer or link to them elsewhere. | Section 11 |

These principles draw on the original harness design (standing rules, the slice budget, conductor-run proof, and keeping the requirement open), pstack (playbook selection, finish one unit before adding more, independent verification, and 24 principles), and the dependency and parent-terminal primitives in Beads and herdr-core.

## 2. Architecture overview

```mermaid
flowchart TB
  you[User] <-->|Requirement, progress, decisions| host[Agent in the current session]
  host -->|need / tree / inbox / answer / accept / retro / promote| hv
  subgraph L3[Conductor: deterministic CLI]
    hv[Permissions, budgets, proof, framing gates, file lock]
  end
  subgraph L2[Agent protocol]
    skills[Role skills: hv-owner / planner / checker / worker / staff]
    rules[Standing rules: standing.md]
    principles[24 principles and their index]
    playbooks[Playbook catalog]
    personas[Persona libraries: requirement, project, global]
  end
  subgraph L1[Runtime: herdr-core]
    hc[Persistent terminals, parentage, labels]
  end
  subgraph L0[Ledger and code]
    bd[Beads: requirements, nodes, dependencies, reports, decisions]
    git[Git: worktrees and branches for code-writing nodes]
  end
  agents[Claude Code agents] -->|Change work structure through hv| hv
  hv --> bd
  hv --> git
  hv -->|hc run| hc
  hc --> agents
  L2 -. Supplies instructions .-> agents
```

A feature requirement might have this task tree:

```mermaid
flowchart TB
  N["Requirement and root owner<br/>Classify as run, staff it, and expand feature"] --> D["design: planner<br/>Persona: sequence-analyst"]
  N --> C["check: checker"]
  N --> U["unit-1: owner<br/>Classify as unit and expand slice"]
  U --> P["claim: planner<br/>Persona: data-steward"]
  U --> K["check: checker"]
  U --> W["work: worker"]
  U --> R["review: checker<br/>Persona: diff-reviewer"]
  W -. Merge after review passes .-> U
  U -. Accept and merge .-> N
  N -. Report .-> H[Current agent relays delivery and accepts with authorization]
```

## 3. Prerequisites

| Dependency | Version | Notes |
|---|---|---|
| `bd` (Beads) | 1.3.x | Set `HV_BD=/path/to/bd` if not on `PATH`. |
| `hc` (herdr-core) | 0.1.21 or later | Runs agents. |
| `claude` (Claude Code) | Current | The only supported real agent backend. |
| Git | Recent | Provides worktrees. |

See the [README](../README.md) for installation and packaging. When you ask an agent to use `hv`, it checks the environment with `hv doctor`, then runs `hv init` in the target repository. Initialization creates a ledger if none exists.

## 4. A complete requirement workflow

| Step | Who | Action | Agent command |
|---|---|---|---|
| 1 | You request work; the current agent acts | Describe the requirement and known data framing. If different readings would change the outcome, data source, or acceptance, the agent shows a concrete example that distinguishes them before recording the requirement and starting the root owner. | `hv need "Support checkout coupons" --need-line "…" --data-line "…" --spawn` |
| 2 | Root owner | If the statements are not yet frozen, read the brief, resolve any material ambiguity with the human, then freeze both statements. | `hv frame` |
| 3 | Root owner | Classify the work as `unit`, `run`, or `program`; staff it with `hv-staff` and write `team.toml`. | — |
| 4 | Root owner | Expand the work. | `hv expand <need> --playbook feature --size run --reason … --team team.toml` |
| 5 | Root owner | Dispatch ready children and wait for reports. | `hv spawn <child>`, then `hv wait` |
| 6 | Child owner | Repeat steps 3 through 5 until the work fits a `slice`. | Same commands |
| 7 | Planner, checker, worker, reviewer | Complete the assigned step and submit a report. | `hv report …` |
| 8 | Each owner | Accept the work with conductor-run proof, then merge when the applicable review passes. | `hv accept`, `hv merge` |
| 9 | Any level | Block on a framing change or an irreversible action. | Report with `--meaning "data: …"`, or use `hv ask`. |
| 10 | You decide; the current agent acts | The agent relays the question, then records your answer. | `hv inbox`, `hv answer <decision> --choice … [--adopt]` |
| 11 | Root owner | Run whole-requirement proof after integration, write a retrospective, and report back. | `hv retro <need>`, then `hv report` |
| 12 | You decide; the current agent acts | The agent presents the delivery and retrospective. With approval, it accepts the root and promotes any approved proposals. | `hv accept <need>`, `hv promote …` |
| 13 | Current agent, only as explicitly authorized | Acceptance does not merge to the main branch, push, or close the requirement. | `git merge hv/<need>`, `git push`, or `bd close <need>` as authorized |

Ask "How far along are we?" or "Is there anything I need to decide?" in the current session. The agent uses `hv tree` or `hv inbox` to answer. In a new session, give the agent the Epic ID and ask where you left off. It checks the current framing, accepted work, and blockers from the [work map](work-map.md) and Git as needed. A status check does not restart or advance the workflow.

## 5. The hv conductor

**Purpose.** The conductor enforces who can manage whom, which work can expand, whether proof passes, and when a human decision is needed. Agents go through it to change task structure, dispatch work, and submit results.

**Implementation.** The native Go CLI embeds configuration and skills. There is no persistent conductor process. Each command reads state, checks the rules, executes, and exits. Writes take `.harness/lock` first. Persistent state lives in Beads, `hc`, Git, and local files.

For a requirement that modifies more than one independent Git repository, see [Workspace projects](workspaces.md).

### Commands for the agent in the current session

These commands are for an unassigned session, not a checklist for the user. The agent confirms decisions in conversation and acts within the resulting authorization.

| Command | Purpose |
|---|---|
| `hv init` | Enable hv in the current project. |
| `hv need <title> [--need-line] [--data-line] [--base branch] [--spawn] [--tool claude\|fake]` | Create one Epic. Single-repository projects also create the integration branch `hv/<need>` and worktree immediately. `--spawn` starts the root owner. |
| `hv tree [need]` | Show the task tree, node roles and states, verdicts, live terminals, labels, and pending decisions. |
| `hv inbox` | List decisions awaiting you, including framing changes and irreversible actions. |
| `hv answer <decision> --choice <choice> [--adopt] [--text new-statement]` | Record an answer. On a framing change, `--adopt` accepts the new statement and updates the requirement. The conductor notifies the requesting node and its parent. |
| `hv accept <need>` | Run the root owner's proof. If it passes, add `hv:accepted` without closing the requirement. |
| `hv burn <node> --reason …` | Discard a non-root node and its subtree. |
| `hv personas [--need <need>]` | List and validate personas in the three libraries. |
| `hv retro <need>` | Write `retro.md`. |
| `hv promote <file> --kind persona\|playbook --to project\|global [--replace]` | Promote a proposal into a library and log it. |
| `hv link-skills <directory> [--all] [--remove]` | Link skills into another tool's skill directory. |

### Commands for managed agents

| Command | Who can use it | Purpose |
|---|---|---|
| `hv frame <need> --need-line … --data-line …` | Root owner, once; the human can change it thereafter | State and freeze the two statements. |
| `hv expand <self> --playbook\|--file … --size … --reason … [--var k=v] [--team file] [--persona step=persona]` | Node owner | Expand children from a playbook. |
| `hv add <self> --role … --title … [--persona] [--review sibling] [--needs] [--blocks]` | Node owner | Add a child. Use `--review` for a review step, or `--repo NAME [--base REF]` for a workspace repository owner. |
| `hv spawn <child> [--tool]` | Direct parent | Start a new agent for the child. |
| `hv take <worker-child>` | Direct parent (owner) | Take on the implementation step personally. |
| `hv report --verdict … --proof … --premise … --meaning … --principles … --note … [--body-file] [--node --attempt]` | Node or owner who took the work | Register a submission for this attempt. `take` returns the assigned step's attempt ID. |
| `hv receipt <node> [--material]` | Node or direct parent | Read the current submission and acceptance record. Read report text on demand when permitted. |
| `hv accept <child>` | Direct parent | Run or check proof. |
| `hv merge <child>` | Direct parent | Merge a child branch after acceptance and applicable review. |
| `hv rework <worker> --review <checker>` | Direct parent | Return the current rejected post-implementation conflict to its unmerged worker. Keeps the implementation; prints the next `spawn` or `take` command. |
| `hv reopen <child>` | Direct parent | Renew stale frame evidence, or rerun a previously accepted checker after its worker has been reworked. |
| `hv burn <child> --reason …` | Direct parent | Discard the subtree without closing the requirement. |
| `hv ask <question> [--kind irreversible\|meaning]` | Node itself | Ask the human and block the node. |
| `hv prime [--node]` | Node itself | Restore identity, work context, and child status. |
| `hv retro <need>` | Root owner | Prepare a retrospective before finishing. |

`hv` sets `HV_BEAD` when it starts a managed agent. An unassigned session without this variable uses what the CLI calls the human entry point. This is not user authorization. Managed agents must not unset it to bypass a restriction.

### Exit codes

| Code | Meaning | What the owner does |
|---|---|---|
| 0 | Success | Continue. |
| 1 | Rule or operation refused, such as a relationship, dependency, budget, or persona check | Read the error and adjust. |
| 2 | Acceptance failed | For a post-implementation `conflict` with unchanged meaning, use `hv rework` while the worker is accepted, unmerged, and the review can be retried. Otherwise read `proof.log`, then retry once or discard and replan. |
| 3 | Merge could not proceed | If the parent already has a merge in progress, finish or abort it yourself and retry. For a conflict from this invocation, resolve the cause or replan. |
| 4 | Waiting for a decision, evidence, review, or a required commit | Proceed with independent work. Recheck `hv receipt` when the blocker clears. This does not count as a verification failure. |

## 6. The Beads ledger

Beads tracks work: requirements, nodes, dependencies, reports, and decisions. It does not store terminal liveness, session state, or heartbeats. An earlier Flowhelm City ledger became difficult to use because it stored runtime state as work.

| Concept | Representation in Beads |
|---|---|
| Requirement | An `epic` labeled `hv:need`, `hv:node`, and `role:owner`. `acceptance_criteria` contains the two frozen statements. Metadata includes `hv_frame_need`, `hv_frame_data`, `hv_base`, and `hv_version`. |
| Node | A descendant ID such as `<need>.1.3`, tagged `hv:node`, `role:<role>`, `step:<step>`, and optionally `persona:<persona>`. Metadata includes `hv_proof`, `hv_workdir`, `hv_branch`, `hv_home`, `hv_verdict`, `hv_fail_count`, `hv_target_bead`, and `hv_persona`. |
| Order | A `blocks` dependency prevents dispatch before the prerequisite is cleared. |
| Submission and acceptance | `hv_attempt`, `hv_submission`, and `hv_acceptance` record the current attempt, the agent's claim, and the conductor's result. Notes contain operation summaries, not report bodies or raw proof commands. |
| Decision | A `decision` with `hv:decision`, `close:human`, `kind:<meaning\|irreversible>`, and `need:<need>`. A dependency blocks the node that asked. |
| State markers | `hv:exhausted` after two failures, `hv:burned` for discarded work, and `hv:accepted` for an accepted root. |

Inspect the ledger directly when needed:

```bash
bd show <node> --json      # Full node record
bd children <node> --json  # Direct children
bd list --label hv:decision --json
```

Prefer `hv tree` and `hv inbox` for routine work. Do not use `bd` to edit hv-managed nodes directly; doing so bypasses conductor rules.

## 7. The herdr-core runtime

`hc` runs each dispatched agent in a persistent terminal. Closing the app window does not end it, and you can attach later. If an owner runs `hv spawn` from an `hc` terminal, `hc` makes the new terminal its child. Ending the parent terminal also ends dependent children.

`hv` labels terminals with `hv=1`, `project=<project-id>`, `need`, `bead`, `role`, `persona`, and `parent_bead`. A typical terminal name is `e2e-6tg-1-3-wk`: the normalized Beads ID followed by a role abbreviation.

Runtime commands, usually used by the current agent rather than directly by the user:

```bash
hc ls --label hv=1              # Live terminals started by hv
hc get <terminal> --json        # Status, labels, and parent terminal
hc read <terminal> --lines 100  # Screen and recent output
hc attach <terminal>            # Take over; Ctrl+\ detaches without stopping it
hc send <terminal> "More context…"  # Send a message
```

Owners use `hv wait` instead of sleeping or polling. A child submission can alert its parent through `hc send`, and a child exit also produces a runtime event. Use `hv receipt` to confirm what was actually submitted. If an agent stalls, inspect it with `hv inspect <node>`. The parent can redispatch a new attempt or discard the node. The new brief identifies the previous attempt rather than treating an old report as current work.

**Optional Herdr Space binding.** Create a Space in Herdr App and use `herdr-app ls` to find its ID. From a terminal connected to the same local core instance, run `hv space bind <need-id> <space-id>`. For the root to appear there too, create the requirement without `--spawn`, bind it, and then run `hv spawn <need-id>`.

- `.harness/spaces.json` keys the binding by project, root Epic, and persistent core ID. A Space binds to one requirement per project and core. Child nodes use the root Epic's binding. `hv spawn` adds `herdr.space` without setting `--parent` or `herdr.tab`. Herdr manages tabs; the core still manages parentage and exits. `hv take` creates no terminal.
- Use `hv space unbind <need-id>` to remove the current core's binding. Binding, rebinding, and unbinding affect future launches only. `hv` reads the core layout but does not create or close Spaces. A saved Space can be read with the app window closed.
- With no binding, agents still launch in the background. When a bound Space is missing or its layout is unreadable, `hv spawn` still starts the agent and includes `space_warning` in JSON. Closing the app window does not stop agents. Closing the Space ends its terminals but does not change Beads status or remove worktrees.

## 8. Worktree isolation and directories

Code-writing nodes use separate worktrees and branches so their writes do not collide. A slice can be discarded without discarding unrelated work. Node home directories mirror the task tree and hold identity, instructions, and work materials.

```text
<project>/
  .harness/
    project.json  lock  personas/  evolution.log  evolution/
    agents/<need>/                    Root owner's home
      AGENT.md brief.md runtime.json proof.log runs/<attempt-id>/
      team/personas/  team.toml  retro.md  proposals/
      1/  1/1/  1/2/ …                Descendant homes
  .worktrees/
    <need>/                           Integration branch hv/<need>
    <need>-1/  <need>-1-3/ …           Code-writing branches hv/<node>
```

| File | Contents |
|---|---|
| `AGENT.md` | Read-only identity and boundaries: role, persona, node, parent, worktree, and absolute paths to required skills and principles. Injected with `--append-system-prompt-file`. |
| `brief.md` | The assigned work, explicit prerequisite outputs, review scope, and a hint about the preceding attempt. |
| `runs/<attempt-id>/report.md` | Attached report text, not the authoritative acceptance input. |
| `runs/<attempt-id>/proof.json` | The raw proof input for the attempt. It does not appear in Beads notes or page JSON. |
| `runtime.json` | `hc` address, terminal name, Claude session ID, persona source and digest, and model. |
| `proof.log` | Checks run during acceptance, their output, and the outcome. |
| `attempts/` | Legacy archives. New reports remain under `runs/`. |

| Role | Working directory |
|---|---|
| Root owner | `.worktrees/<need>` |
| Child owner or worker | Its own `.worktrees/<node>`, branched from the parent |
| Planner or checker | Parent worktree, read-only |
| Reviewer | Target worktree, read-only |

The identity file is not named `CLAUDE.md` or `AGENTS.md`, so a tool does not pick up a parent's identity by searching ancestor directories.

**Lifecycle.** After a successful `merge`, hv attempts to remove the merged worktree and branch. If cleanup fails, the result includes `cleanup_warning`; the merge itself is still recorded. `burn` forcibly removes the discarded subtree's worktrees. Node homes remain available for audit. After closing a requirement, clean up `.harness/agents/<need>` and the requirement worktree manually when appropriate.

## 9. Roles and personas

The four roles separate responsibilities and provide fixed constraints enforced by the conductor. Personas layer configurable expertise on top. A persona cannot relax its role's restrictions.

### The four roles

| Role | Responsibility | Writes code | Can dispatch children | Special verdict | Proof |
|---|---|---|---|---|---|
| owner | Size, select a playbook, staff, dispatch, accept, and merge | Can `take` at unit size | Yes | — | Whole-unit `ran:` proof |
| planner | Claim covering steps, sequence, data source, impact, and data shape | No; edit tools disabled | No | `hypothesis`, with a `ran:` command to run later | `file:line` |
| checker | Independently check the claim or review the diff | No | No | `conflict` | `file:line` |
| worker | Implement and commit in the assigned worktree | Yes | No | — | `ran:` |

Defaults are in `roles/<role>.toml`: model, permission mode, additional disallowed tools, and required principles. All four currently default to Claude Code, `opus`, and `bypassPermissions`.

### Personas

A persona combines a role with specialization guidance, additional principles, a model, and additional disallowed tools. Libraries nearer to the requirement win:

| Library | Location | Who writes it |
|---|---|---|
| Requirement | `.harness/agents/<need>/team/personas/` | The owner, following `hv-staff` |
| Project | `.harness/personas/` | The current agent runs `hv promote --to project` after you approve. |
| Global | Built-in `personas/` and user-level overrides | The current agent runs `hv promote --to global` after you approve. |

| Built-in persona | Role | Specialization |
|---|---|---|
| data-steward | planner | Authoritative data, old and new shapes, reconciliation |
| sequence-analyst | planner | Before-and-after sequencing expressed as a state machine |
| perf-analyst | planner | Measure before drawing conclusions |
| schema-checker | checker | Check data framing against schemas and migrations |
| diff-reviewer | checker | Inspect the full diff for changes proof does not cover |
| migration-worker | worker | Idempotent migrations, dual writes, and reconciliation scripts |
| test-first-worker | worker | Write a failing test before fixing the issue |
| integrator | owner | Merge sequencing and conflict handling across units |

The conductor validates that a persona matches the step's role, does not set `writes` or `disallowed_tools`, names only existing principles, and supplies a nonempty `prompt`. `permission_mode` can only tighten the role default, in this order: `bypassPermissions`, `auto`, `acceptEdits`, `dontAsk`, `manual`, `plan`.

```bash
hv personas
hv expand <node> … --team team.toml
hv expand <node> … --persona claim=data-steward
hv add <node> --role checker --title "Review X" --persona diff-reviewer --review <node>.3
```

See [Configuration reference](#16-configuration-reference) for the persona format.

## 10. Playbooks

A playbook defines how to decompose a node. Owners can choose a catalog entry or write a custom playbook. `slice` is the base case of the recursion.

| Playbook | When to use it | Steps |
|---|---|---|
| `slice` | A `unit` within the slice budget: at most five steps, at most one new data source, and one module touched | Claim → check → implement → review (`diff-reviewer`) |
| `feature` | A `run` that adds or changes behavior | Design → check → first `unit` with an owner; add more units with `hv add` only after the first works |
| `bugfix` | A `run` that fixes a defect | Reproduce → find root cause → check → fix |
| `data-change` | A `run` that changes a data source or table | Frame data → check → test data → add new shape → dual-write and reconcile → switch reads → remove old path |
| `spike` | An open question | Investigate → check the conclusion |

The conductor enforces size rules: a `unit` only expands `slice`, and `slice` only expands at `unit` size. The deepest level (depth 3) cannot host an owner. A `program` can have only owner, planner, or checker children.

Lookup order starts with the file specified by `--file`, then project playbooks in `<project>/.harness/playbooks/`, and then the built-in catalog under `hv/playbooks/`.

Custom playbooks use the Beads formula format:

```toml
formula = "my-flow"
description = "One-line description"

[vars.scope]
required = true

[[steps]]
id = "claim"
title = "Claim: {{scope}}"
description = "What to do and what proof to supply"
labels = ["role:planner", "persona:data-steward"]   # Exactly one role:; persona: is optional
[steps.metadata]
hv_proof = "file-or-hypothesis"                     # ran | file | file-or-hypothesis
hv_timeout = 120                                    # Optional proof timeout in seconds

[[steps]]
id = "review"
title = "Review"
needs = ["claim"]
labels = ["role:checker"]
[steps.metadata]
hv_proof = "file"
hv_target = "claim"                                 # Checker only; target must also appear in needs
```

When a step consumes code or files from an upstream worker or owner, list that
step ID in both `needs` and `[steps.metadata].hv_code_needs`. hv checks that the
accepted commit is in the checkout the downstream agent will use. Plain `needs`
still allows handoff of reports without a merge; reviewers can still start in
the accepted worker's worktree before merging it. The code dependency checks
apply to playbook nodes expanded with this metadata.

## 11. Skills, standing rules, and principles

Maintain each skill in one place. Every level follows the same standing rules. Roles and playbook steps name the relevant principles, and the conductor enforces rules that code can check.

### Skills

All skills live under `hv/.agents/skills/`. See the full [skill catalog](skills.md).

| Skill | Audience | Purpose |
|---|---|---|
| `hv-owner` | Owners | Size the work, select a playbook, staff and dispatch children, accept, review, merge, report, and run the retrospective. The same skill applies to all owner levels. |
| `hv-staff` | Owners before each expansion | Pick personas based on risk or define requirement-level personas and write `team.toml`. |
| `hv-planner` | Planners | Write claims, know when to submit `hypothesis`, and check the frozen statements. |
| `hv-checker` | Checkers | Independently verify claims or review a diff. |
| `hv-worker` | Workers | Stay within the checked scope, work in small rerunnable units, and supply proof. |
| `hv-principles` | All agents | Look up the 24 principles and their role assignments. |
| `principle-*` and `benchmark-checklist` | On demand | Read pstack principles and checklist content under the MIT license. |

| Consumer | How it finds skills |
|---|---|
| Claude Code launched by hv | `--plugin-dir <extracted-bundled-plugin>`; `.agents` itself is the plugin root. |
| Any agent | Follow the absolute paths in `AGENT.md`. |
| Developing hv in this repository | `hv/.claude/skills -> ../.agents/skills` |
| Discovery by Codex or Cursor | `hv install-skills ~/.agents/skills` writes directories, including principles. |

### Standing rules

Every agent reads `rules/standing.md` before working. It covers precedence, human decisions, slice budget, proof, two-failure handling, parent-child communication, roles and personas, tools, and leaving the requirement open.

**Precedence:** user instructions, standing rules, playbook steps, principles, tool defaults, in that order.

### Principles

The 24 pstack principles apply through three mechanisms, from strongest to weakest:

1. **Conductor checks.** For example, two failed acceptances prevent another dispatch (`attack-the-premise`); the conductor runs proof (`prove-it-works`); uncleared prerequisites block the next step (`sequence-verifiable-units`); and code-writing nodes have separate worktrees (`separate-before-serializing-shared-state`).
2. **Role assignment or step guidance.** `AGENT.md` names required principles, and playbook descriptions may call out others.
3. **Index lookup.** Agents select additional principles from `hv-principles` as needed.

Submit `--principles "principle → decision it changed"`. The retrospective counts these references.

## 12. Reports, proof, and acceptance

A claim of completion is not acceptance. Every attempt ends with a structured submission, which the parent checks by asking the conductor to run proof or inspect evidence.

`hv report` registers the structured submission in Beads. When an original report is attached, the material file contains a header like this followed by the body:

```text
VERDICT: VERIFIED | NOT VERIFIED | INCONCLUSIVE | conflict | hypothesis
PROOF: ran:<command> | <file>:<line>
PREMISE: <assumption behind this step>
MEANING: unchanged | need: <new requirement statement> | data: <new data statement>
PRINCIPLES: <principle> → <decision it changed>; …
NOTE: <one sentence>

(Detailed report from --body-file)
```

- `VERIFIED` is a claim awaiting a check. Only a planner may submit `hypothesis`; once accepted, its proof still has to run when the parent is verified.
- `INCONCLUSIVE`, `NOT VERIFIED`, and `conflict` cannot pass acceptance. Only a checker can report `conflict`.

| Proof type | How the conductor checks it |
|---|---|
| `file:line` | The file must be UTF-8 source text within the worktree, not `.md`, and the line must exist. |
| `ran:<command>` | Runs in the node's worktree without a shell, subject to program and argument-pattern denylists and an environment allowlist. The default timeout is 60 seconds. A zero exit status passes this check. |
| `ran:` on a `hypothesis` | Checks against the denylist. Parent acceptance reads and runs the proof identified by the accepted hypothesis attempt. |

Do not use pipes, `&&`, `sh -c`, or `python -c` for proof. Do not push, merge, delete, or invoke `hv`, `bd`, `hc`, or `gh` from the proof command. For a multi-step check, write and commit a script and use `ran: ./scripts/<script>`. Reviewers inspect the diff to understand what the script does internally.

| `hv accept` outcome | Effect |
|---|---|
| Proof passes | Close the child or add `hv:accepted` to the root; stop the agent's terminal. |
| Proof fails | Increment the failure count, retain the attempt material, and reopen the node. The second failure adds `hv:exhausted`. Discard an exhausted child and replan; an exhausted root cannot be burned or redispatched, so replan in a new Epic. |
| Waiting for a human, stale framing, or unavailable required material | Exit 4 without counting an acceptance failure. |
| No submission for the current attempt | Refuse acceptance. Use `hv receipt <node>` to check the ledger or `hv inspect <node>` for runtime context. |

To run `hv merge`, the child must be accepted, its working directory must have no uncommitted changes, and reviews targeting it must pass. Current records also require the merged Git SHA to match acceptance and review.

For a worker the owner completed with `hv take`, the owner cannot pass acceptance until any declared review for that work has passed. Retries keep the original review base.

For a technical counterexample against an accepted worker, first accept the checker submission: `conflict` is a rejection (exit 2). With unchanged meaning and retry budget remaining, `hv rework <worker> --review <checker>` reopens the worker, not the requirement. Its checkout must still be clean at the accepted commit. Dispatch it again using the returned command. Both that worker and the reporting checker receive the fingerprint-checked counterexample in their new briefs, not as new proof. Accept the new worker attempt and redispatch all declared reviews (reopen any already closed for the old attempt). Merge only after they pass. Old checker attempts that predate target-attempt tracking cannot authorize rework; obtain a fresh review rather than guessing its target.

After a frame change, use `hv reopen` only on closed upstream steps that need new evidence, then redispatch and accept them in dependency order before retrying the downstream step. This preserves dependency edges and earlier reports. It does not revert code already merged into the parent.

## 13. Human decisions and security boundaries

Ask the human when approval matters; enforce what can be checked in code rather than relying on prompts alone.

### When the human is asked

| Gate | Trigger | Your decision | Current agent action |
|---|---|---|---|
| Requirement or data framing change | A report uses `MEANING: need: …` or `data: …`; hv records a decision and blocks the node. | Adopt the new statement or keep the original. | Check `hv inbox` and record `hv answer`. Add `--adopt` only when approved. |
| Irreversible action | A node calls `hv ask`. | Authorize or decline the action. | Record `hv answer`; act only within the explicit authorization. |
| Delivery | The root owner reports. | Whether to accept; separately, whether to merge, push, or close. | Run `hv accept <need>` and take later actions only as authorized. |
| Promotion | The retrospective contains a proposal. | Whether to adopt it and at what level. | Run `hv promote …` after approval. |

There is no upfront review gate. Instead, the two framing statements should cite the original request or code and be independently checked; start with just one unit; and stop for a human decision if either statement changes.

### Enforced boundaries

| Boundary | Rule |
|---|---|
| Hierarchy | Only direct parents may dispatch, take, accept, rework, merge, reopen, or discard their children. The human manages the root directly, and can explicitly discard any non-root subtree. |
| Budgets | Depth ≤ 3, live children per parent ≤ 3, live agents per project ≤ 6, exhaustion after two failed acceptances. |
| One agent per node | A live agent prevents another launch for that node. |
| Tools | `config/policy.toml` `[agent]` configures Claude Code tool restrictions for managed agents, including built-in subagents, push, PR creation, main branch changes, and `reset --hard`. Planner and checker roles also disable editing tools. |
| Proof commands | Subject to the `[proof]` denial rules. |
| Main branch | Managed agents do not change it. The current user-facing agent can merge only with explicit authorization. |
| Personas | Can only tighten a role's constraints. |

**These are not a sandbox.** A worker in `bypassPermissions` mode can run commands with access to any path available to its process. `hc` is not a sandbox either. The practical protections are isolated Git worktrees that can be discarded, configured tool restrictions, and independent diff review.

## 14. Workflow evolution

Improve the team and workflow through use, but require approval and preserve a version record rather than letting instructions drift.

| Scope | How it evolves | Decision owner |
|---|---|---|
| Within a requirement | After the first unit, use `hv add --persona` to add a specialist or define a requirement-level persona. | The owner, for direct children only |
| Across requirements | The root owner runs `hv retro` and puts suggested persona or playbook changes in `proposals/`. | You decide what to promote; the current agent runs `hv promote`. |

`retro.md` includes the hv version and frozen statements; each node's role, persona and source digest, state, verdict, and failure count; rejection reasons; framing changes and answers; principle references and how often the referencing node passed; and where to write proposals.

**Promotion.** The current agent runs `hv promote` only after approval. Managed agents can propose changes but cannot promote them. The conductor validates the persona or playbook. Replacing a file requires `--replace` and archives the earlier version under `.harness/evolution/`. Each promotion appends a record to `.harness/evolution.log` with time, source, digest, replaced digest, and hv version. Global promotion writes a user-level override without modifying built-in resources.

**Traceability.** At creation each requirement records `hv_version`, the hv commit with `-dirty` appended if there are uncommitted changes. Each agent's `runtime.json` records its persona's library and digest.

## 15. Example requests

| What I say in the conversation | What the current agent does |
|---|---|
| "Use hv for this requirement. Treat … as the source of truth." | Record the requirement and start the root owner. |
| "How far along are we? Do I need to decide anything?" | Check the task tree and inbox, then explain the state. |
| "Find out where the root owner is stuck." | Inspect root state and output, then relay the diagnosis. |
| "Adopt this framing" or "Keep the old framing because …" | Record the decision and update the statement only if adopted. |
| "This slice is going in the wrong direction. Discard it and its subtree." | Confirm target and impact, then discard the subtree and leave the requirement open. |
| "Recommend a persona for checking the data." | Review available personas and recommend one for the task. |
| "Summarize the retrospective and make this a project persona." | Present the retrospective and promote the proposal only to the requested scope. |
| "Accept this delivery, but do not merge it to the main branch." | Run root acceptance and report the result without merging or pushing. |

## 16. Configuration reference

### `config/policy.toml`

```toml
max_depth = 3            # The requirement is at depth 0
max_live_children = 3    # Live child agents per parent
max_live_total = 6       # Live agents per project
max_failures = 2         # Failed acceptances before exhaustion
proof_timeout = 60       # Proof timeout in seconds

[proof]
deny_programs = [...]    # Programs unavailable to proof commands
deny_patterns = [...]    # Denied proof command patterns (fnmatch)
env_passthrough = [...]  # Environment variables passed to proof commands

[agent]
disallowed_tools = [...] # Tools disallowed for all managed Claude Code agents
```

### `roles/<role>.toml`

```toml
description = "…"
writes = true                          # Only owner and worker; do not change
principles = ["…"]                     # Principles required by default for this role

[launch]
tool = "claude"
model = "opus"
permission_mode = "bypassPermissions"
extra_disallowed_tools = []            # Additional tools disallowed for this role
```

### Persona `<name>.toml`

```toml
kind = "planner"                       # Required; one of the four roles
description = "One-line description"
principles = ["…"]                     # Added to the role defaults
prompt = """Specialization guidance (required)"""

[launch]                               # Optional; can only tighten restrictions
model = "sonnet"
tool = "claude"
permission_mode = "acceptEdits"
extra_disallowed_tools = ["Bash(curl *)"]
```

### `team.toml`

```toml
# Explain why these personas fit the steps
[personas]
claim = "data-steward"                 # Step ID = persona name
check = "schema-checker"
```

### Environment variables

| Variable | Purpose |
|---|---|
| `HV_BD` | Path to `bd` |
| `HV_HC` | Path to `hc` |
| `HV_TOOL` | Override the tool used for newly launched agents (`claude` or `fake`) |
| `HV_PROJECT` | Explicit project root; defaults to Git discovery |
| `HV_FAKE_PLAN` | Scripted plan for the fake agent |
| `HV_BEAD` and other per-agent `HV_*` variables | Set by hv at dispatch; do not set them manually to change identity. |

## 17. Tests

```bash
go test ./...
go test -tags integration -run TestNativeWorkflow -count=1 -timeout 10m ./cmd/hv
```

End-to-end tests build the native CLI and use real Git, Beads, and herdr-core in isolated sessions with a Go fake agent. They do not invoke a model or modify default runtime data. Set `HV_BD` or `HV_HC` to select backend executables when needed. Coverage includes two-level recursion, personas, review, denied proof, concurrency budgets, exhaustion, framing changes, staffing, retrospectives, promotion, and node-based wait and inspection. Set `HV_KEEP_E2E=1` to retain the fixture for inspection.

## 18. Known limits and open validation

| Area | Status |
|---|---|
| Interactive Claude Code | **Not yet validated.** Check `--plugin-dir`, `--append-system-prompt-file`, pattern-based tool denials in `bypassPermissions`, trust dialogs in new worktrees, and status reporting under `hc`. |
| Persona effectiveness | Requires retrospective data from real model runs. |
| Herdr App | Can bind an existing local Space. Does not create Spaces, arrange a fixed layout, or move existing terminals. |
| Agent backends | Only Claude Code is supported for real runs. Codex integration is a design proposal. |
| Proof scripts | The command denylist does not inspect script internals. Reviewers check the diff. |
| Caller identity | Environment-based convention, not a security boundary. |
| Deferred work | Supervisor process, external notifications, environment tiers, Beads backup, automatic directory cleanup, and cross-version outcome metrics. |
| `promote --to global` | Not yet covered by an end-to-end test; it shares the project promotion path. |
