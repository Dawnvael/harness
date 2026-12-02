# hv

`hv` is a local collaboration tool for coding agents. It organizes recursive teams on top of [Beads](https://github.com/gastownhall/beads) and [herdr-core](https://github.com/herdrdev/herdr-core) (`hc`).

- Give the agent in your current conversation a requirement in plain language. It uses `hv` to create an Epic and launch its root owner.
- The owner chooses a playbook and breaks the Epic into child nodes. Each owner is responsible for its own direct children; child owners repeat that process at their level.
- The parent initiates acceptance. `hv` runs or checks the proof rather than trusting a claim of completion.
- The agent in your conversation reports progress and asks you for decisions. You do not need to run commands yourself.

`hv` ships as a native Go CLI and agent skills. Start with the [shared architecture and terminology](docs/mental-model.md), then see the [architecture](docs/architecture.md), [usage guide](docs/guide.md), and [skill catalog](docs/skills.md). `hv serve` provides a [work map](docs/work-map.md) and [read-only API](docs/observer-api.md) for tracing work from project to evidence.

## Three layers

| Layer | Responsibility | Implementation |
|---|---|---|
| Ledger | Requirements, nodes, dependencies, decisions, submissions, and acceptance records | One Beads ledger per project or workspace |
| Runtime | Long-lived terminals and their parent-child relationships | herdr-core, via `hc run` |
| Orchestration | Validate and execute changes to the work graph, dispatch, acceptance, and merge | The `hv` Go CLI |

Agents follow the role skills in `.agents/skills/hv-*` and the standing rules in `rules/standing.md`.

## Design influences and credits

`hv` draws on pstack's engineering practices: choose a playbook that fits the work, finish one small unit before starting more, and separate implementation from independent verification. In `hv`, these ideas inform the `slice` playbook and the CLI's checks for dependencies, proof at acceptance, and declared reviews before merge. Other principles guide agent judgment rather than being enforced by the CLI.

`hv` also bundles 24 principle skills and a benchmark checklist from pstack by Lauren Tan. See the [skill catalog](docs/skills.md) for how they are used and the [pstack MIT license](.agents/LICENSE-pstack) for the license and copyright notice.

## Repository layout

```text
cmd/hv/                    Go CLI, launch entry points, test doubles, and integration tests
internal/harness/          Engine, Beads/hc/Git adapters, workflow operations, and read model
internal/observerweb/      Local read-only HTTP API and embedded work map
resources.go               Embeds rules, playbooks, personas, and skills in the binary
personas/*.toml            Eight built-in personas
config/policy.toml         Budgets and denylists
roles/*.toml               Owner, planner, checker, worker: models, permissions, tools, principles
rules/standing.md          Standing rules
playbooks/*.formula.toml   slice, feature, bugfix, data-change, spike (Beads Formula format)
.agents/                   Canonical skills directory and Claude Code plugin root
  .claude-plugin/plugin.json
  skills/hv-*/SKILL.md     Role and workflow skills, including the principle index
  skills/principle-*/SKILL.md and benchmark-checklist/SKILL.md  From pstack (see .agents/LICENSE-pstack)
.claude/skills             Symlink to ../.agents/skills for developing hv in Claude Code
scripts/                   Cross-platform packaging and macOS distribution verification
```

For a [multi-repository workspace](docs/workspaces.md), use one Beads ledger and one Epic per requirement, even when the workspace root is not a Git repository. In a single-repository project, `hv` locally excludes `.beads/`, `.harness/` and `.worktrees/` through `.git/info/exclude`:

```text
<project>/.harness/project.json
<project>/.harness/agents/<epic>/<child-path>/   One agent home per node
    AGENT.md                     Read-only identity and boundaries, injected at launch
    brief.md                     Assignment, verified prerequisites, and previous attempt hint
    runs/<attempt-id>/report.md  Optional report text, or required claim/checker material
    runs/<attempt-id>/proof.json Raw proof input for this attempt
    proof.log                    Checks performed by hv, labeled by attempt ID
    runtime.json                 hc address and agent session mapping
    attempts/                    Legacy report archives
<project>/.worktrees/<node>/      Separate worktree and hv/<node> branch for writing nodes
```

## Installation and packaging (macOS / Windows)

**`hv` is a native Go CLI. It needs neither Python nor a source checkout at runtime.** Configuration, roles, playbooks, personas, and skills are embedded. Put `hv` (`hv.exe` on Windows) on `PATH` and import the skills into the agent host:

```bash
hv install-skills ~/.claude/skills
hv doctor
# In the Git project you want to manage:
hv init
```

In PowerShell use `hv install-skills "$HOME/.claude/skills"`. The command exports ordinary directories without requiring symlink privileges and refuses to overwrite differing files. `hv init` creates a missing Beads ledger but preserves an existing one.

Use `/hv-mode` followed by your task when you want the agent to choose the smallest workflow that can verify it. For example, `/hv-mode Find out why checkout ignores this coupon` stays in the current session, as do focused edits that can be verified there. If the work needs independent verification, staged acceptance, or coordinated changes across repositories, `/hv-mode` authorizes starting an Epic and routine dispatch without asking again. Existing approval gates for publishing, merging to main, or touching real data still apply. If you already know you want an hv-managed workflow, ask for it directly or use `/hv-workflow`.

### Distribution layout

Run `sh scripts/package.sh` on macOS or Linux to build four native archives in `dist/packages/`. Requires Go 1.22+, `tar`, and `zip`. You can also build individual targets:

```bash
go build -trimpath -o dist/macos/hv ./cmd/hv
./dist/macos/hv install-skills dist/macos/skills
GOOS=windows GOARCH=amd64 go build -trimpath -o dist/windows-amd64/hv.exe ./cmd/hv
./dist/macos/hv install-skills dist/windows-amd64/skills
```

- Use `hv` / `hv.exe` and `skills/` as the entry points. You can also copy just the binary and export its skills later.
- **`bd` and `hc` remain dependencies.** Put platform-specific binaries and the necessary upstream files and licenses in `libexec/` next to `hv` if bundling them. Resolution order is `HV_BD` / `HV_HC`, `libexec/`, then `PATH`. Builds do not download or bundle backends automatically. Git and an executable `claude` are also required for real agent runs.
- `hv doctor` checks dependencies without installing anything, logging in, or launching agents. `HV_DATA_HOME` overrides the user data directory. The embedded plugin is extracted there by content version, separate from user persona and playbook overrides. `HV_ROOT` is an explicit development override, not an installation requirement.
- `hv wait` reports why an agent woke, not an acceptance result. `hv inspect <node>` reads session output by node ID rather than a terminal address.

The native workflow has been verified on macOS. Windows builds have been cross-compiled but not run end to end natively. The [upstream herdr-core Windows package](https://github.com/herdrdev/herdr-core#readme) is x86-64.

## Usage

### Personal collaboration in ordinary sessions

Use `/collab-init` to create a local manual describing how you want an agent to work with you. Use `/collab-init --global` for defaults across projects and `/collab-maintain` to update them. This does not require `hv init` or an Epic. Run `hv install-skills "$HOME/.claude/skills"` and start a new session. The agent can discover `collab` from its description, or you can invoke it with `/collab`. See the [personal collaboration guide](docs/collaboration.md) for scope and privacy details.

### Work in your current agent conversation

- **Make a request:** "Use hv to add coupons at checkout. One coupon can reduce the order total; the `coupons` table is the source of truth."
- **Check progress:** "What step are we on? Is anything waiting for my decision?" You can also ask for available personas or a retrospective.
- **Make decisions:** "Adopt this data statement," "Accept this delivery," or "Promote this proposal to the project library." The agent acts only after getting your decision.

### Group an Epic's agents in Herdr (optional)

Create a Space in Herdr App and get its actual ID with `herdr-app ls`. In a terminal using the same herdr-core instance:

```bash
hv need "Add checkout coupons"  # Omit --spawn; note the returned Epic ID.
hv space bind "$EPIC_ID" "$SPACE_ID"
hv spawn "$EPIC_ID"
```

Future launches and retries for that Epic join the same Space without changing native `hc` terminal parentage. `hv space unbind "$EPIC_ID"` affects future launches only. Closing the App window is not the same as closing a Space: **closing a Space ends its terminals, but does not close the Epic.**

### Browse work across projects

Register initialized projects or workspaces once, then open the global work directory:

```bash
hv project add /path/to/application
hv project add /path/to/workspace --name "Platform workspace"
hv serve --global
```

The directory lists Epics in every registered project, including closed Epics. Search by title, ID, or requirement, filter by project or ledger status, and open any Epic to explore its work map. Returning to the directory keeps your filters, expanded groups, and scroll position. Use **Refresh** to reread the directory after changes. `hv project list` shows registrations and their keys. `hv project remove <project-key>` removes only the registration, not the project's ledger or work.

For the original single-project view, run `hv serve` in an initialized project. Both modes accept `--runtime` and `--show-evidence-text`, for example:

```bash
hv serve --global --runtime --show-evidence-text
```

Open the printed address (default `http://127.0.0.1:8787/`) and paste the access token. You can supply a random token through `HV_SERVE_TOKEN`; the server will not print that configured value. Open an Epic, follow dependencies into a slice, and select a node to see reports and proof. Switch between the route map and the outline. Stopping the observer does not stop agents. `--listen` accepts only a loopback address and port.

`--runtime` queries the current `hc` instance on node detail requests. Use the same `HC_SESSION` and other runtime settings as the workflow. Some `hc` versions start their core when queried. The default does not query `hc`. `--show-evidence-text` enables bounded excerpts on demand, not automatic redaction. The web interface cannot answer decisions, accept work, merge, or run proofs. See the [read-only API](docs/observer-api.md).

### Commands the agent runs on your behalf

The agent follows `hv-workflow`: `hv need ... --spawn` creates an Epic and launches its root owner; `hv tree` and `hv inbox` show progress and decisions; `hv personas` and `hv retro` show staffing and retrospective information. After explicit authorization, the agent can run `hv answer`, `hv accept`, or `hv promote`.

After root acceptance, the code is on `hv/<epic>`. Acceptance does not automatically merge into main, push, or close the Epic. The agent in your current conversation needs explicit authorization for those actions.

### Commands for managed agents

| Command | Caller | Purpose |
|---|---|---|
| `hv frame` | Root owner, once; only a human can revise it afterward | Freeze the requirement and data statements |
| `hv expand` / `hv add` | The node's owner | Expand a playbook (`--team`, `--persona step=persona`) or add a child, optionally with `--persona` or `--review <sibling>` |
| `hv retro` | Root owner or human | Generate a retrospective; put proposals in `proposals/` |
| `hv spawn` | Direct parent | Launch a child agent with a terminal, worktree as applicable, and agent home |
| `hv rework` | Direct parent | Send a rejected review counterexample back to the unmerged worker; preserve its work and require fresh review |
| `hv take` | Direct parent | Take a worker step without launching a separate agent |
| `hv report` | Node itself or owner that took the step | Submit the current attempt; `--meaning` is required |
| `hv receipt` | Node itself or direct parent | Read the current submission and acceptance from Beads; `--material` reads report text on demand |
| `hv accept` | Direct parent | Run or check the current proof |
| `hv merge` | Direct parent | Merge an accepted child into the parent branch |
| `hv burn` | Direct parent | Discard the child and subtree without closing the Epic |
| `hv ask` | Node itself | Open a blocking human decision before an irreversible operation |
| `hv prime` | Node itself | Restore identity, task, and child status when context is lost |

`HV_BEAD` identifies the calling node. A session without a node uses the human entry point; that identifies the calling context, not user authorization. Managed agents must not clear the variable to switch identities.

### Rules enforced by hv

| Rule | Behavior |
|---|---|
| Direct hierarchy | `spawn`, `take`, `rework`, `accept`, `merge`, and `burn` are limited to direct parents. Humans directly manage Epic roots, but may discard any non-root node. |
| Frame changes stop work | `MEANING` is required. `need: ...` or `data: ...` creates a decision that only a human can close. The affected node cannot be accepted or relaunched while blocked. A response notifies the node and parent; a changed frame makes the old attempt stale. |
| Proof | Use `ran:<command>` or `file:line` pointing to existing non-Markdown code in the worktree. Commands do not run through a shell, pass the denylist in `config/policy.toml`, get only allowed environment variables, and have a timeout. |
| Hypotheses | Only a planner can report `hypothesis`. Supply a `ran:` command for the parent acceptance to run later. |
| Failure limit | After two failed acceptances by default, `hv:exhausted` prevents relaunch. Return an unchanged-meaning implementation conflict with `hv rework` before that limit; once exhausted, discard and replan. |
| Budgets | Default depth 3, up to 3 live children per parent and 6 live agents per project. Units expand only `slice`; the last depth cannot contain an owner. |
| Dependencies and ownership | Blocked nodes and nodes with an already-running agent cannot be launched. |
| Persona restrictions | A persona must match the step role. It cannot set `writes` or `disallowed_tools`, loosen permissions, or remove required tool restrictions or principles. |
| Review before merge | A declared review must be accepted before `hv merge` can proceed. New records also require the accepted and reviewed Git SHA to match the merge target. |
| Human-controlled promotion | Only a human can run `hv promote`. Replaced personas and playbooks are archived, and actions are recorded in `.harness/evolution.log`. |
| Serialized writes | `hv` serializes its own write operations with `.harness/lock`. |

### Agent launch

`hv spawn` prepares the worktree, `AGENT.md`, and `brief.md`, and starts a command like:

```text
hc run --bg --name <node>-<role-abbreviation> --cwd <workdir> --label hv=1 --label bead=... --label parent_bead=... \
  -- hv _exec-agent HV_BEAD=... HV_ROLE=... HV_HOME=... HV_PARENT_TERM=... -- \
  claude --plugin-dir <embedded-plugin-path> --model ... --permission-mode bypassPermissions \
    --add-dir <agent-home> --append-system-prompt-file <agent-home>/AGENT.md --session-id <uuid> \
    --disallowed-tools Agent "Bash(git push:*)" ... -n <name> "Read <agent-home>/brief.md and follow the hv-<role> skill."
```

Writing roles normally get their own worktrees. Read-only roles use the relevant parent's or review target's worktree. `hc` uses the calling terminal as the parent. When the parent exits, its child terminals normally exit too.

## Roles and personas

Roles are fixed: `owner`, `planner`, `checker`, `worker`. They define authority and reporting rules. Personas add expertise, extra principles, a model choice, and tool restrictions.

| Layer | Location | Who creates it |
|---|---|---|
| Epic | `<project>/.harness/agents/<epic>/team/personas/` | The owner, using hv-staff |
| Project | `<project>/.harness/personas/` | The current agent runs `hv promote --to project` with human approval |
| Global | Built-in `personas/` plus user overrides | The current agent runs `hv promote --to global` with human approval |

Lookup uses Epic, then project, then global. Built-in personas:

- **Checker:** `diff-reviewer`, `schema-checker`
- **Planner:** `data-steward`, `sequence-analyst`, `perf-analyst`
- **Worker:** `migration-worker`, `test-first-worker`
- **Owner:** `integrator`

A `slice` runs claim, check, implementation, and post-implementation review. The `diff-reviewer` reads the full diff in the worker's worktree without editing it.

Within an Epic, use `hv add --persona` for additional specialist work. Across Epics, `hv retro` produces a retrospective and proposals; promotion requires human approval. Each Epic records `hv_version`. Agent runtime mappings record the persona layer and digest for later comparison.

## One source for skills

`.agents/skills/` is the canonical directory. Other entry points reference or link to it:

| Consumer | How it gets skills |
|---|---|
| Claude Code agents launched by `hv` | `--plugin-dir` points to the extracted embedded plugin. `.agents` is its root, with real skill directories. |
| Any supported agent host | `AGENT.md` lists absolute skill paths; agent-side discovery is not required. |
| Claude Code while developing `hv` | `.claude/skills` links to `../.agents/skills` inside the repository. |
| Existing agent conversations | `hv install-skills <host-skill-directory>` exports the skills. `link-skills` is still available for directory links. |

Claude Code follows links in sessions started with `--plugin-dir`; installed plugins and project skills restrict links to their own roots. That is why `.agents` is the plugin root rather than a link outside it. User-level skill links have not been verified.

## Who advances the workflow?

There is no supervisor daemon. Each owner uses `hv wait` for direct child events, initiates acceptance, and decides whether to relaunch or discard. A human answer notifies the blocked node and its parent so they can recheck the ledger.

## Tests

```bash
go test ./...
# Real Git, bd, and hc with a Go fake agent:
go test -tags integration -run '^(TestNativeWorkflow|TestReviewReworkLoop)$' -count=1 -timeout 10m ./cmd/hv
go build -o dist/hv ./cmd/hv
sh scripts/smoke-package.sh dist/hv  # macOS portable package without Python
```

Use `HV_BD` and `HV_HC` to specify backends outside `PATH`. End-to-end tests use temporary Git repositories, isolated `hc` sessions and state directories, and no model calls. Set `HV_KEEP_E2E=1` to retain test files. Coverage includes nested owners, review and merge gates, staffing and promotion, proof retries and budgets, frame decisions, receipt handoffs, Space grouping, and runtime inspection.

## Known limitations

- **Real Claude Code runs are not yet verified end to end.** Open questions include interactive `--plugin-dir` and `--append-system-prompt-file`, pattern-based `--disallowed-tools` under bypassPermissions, trust prompts in new worktrees, and agent status reporting under `hc`.
- The proof denylist checks the command itself. Reviewers and owners inspect scripts for what they actually do.
- `HV_BEAD` is a same-account trust convention, not a security boundary.
- The supervisor daemon, external notifications, environment tiers, Beads backups and cleanup, other agent hosts such as Codex or pi, and version-by-version outcome statistics are not implemented.
- `hv promote --to global` writes a user override, not embedded resources. Go tests cover replacement and archiving.
- The effect of personas on real models still needs to be evaluated using retrospective data.
