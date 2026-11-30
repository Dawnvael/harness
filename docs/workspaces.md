# Workspace projects

Use a workspace when one requirement can change several independent Git
repositories. A workspace has **one local Beads ledger**, and `hv need` creates
**one top-level Epic** in it. Git work happens in the repositories bound to
that Epic's children; Beads does not create one Epic per repository.

## Set up

At the workspace root (which does not have to be a Git repository), create
`.harness/workspace.toml` with paths relative to the root:

```toml
primary_repo = "app"

[repos.app]
path = "application"
access = "write"
protected_branches = ["prd", "test", "release-*", "feat-*"]

[repos.migrations]
path = "database-migrations"
access = "write"

[repos.contracts]
path = "reference-contracts"
access = "reference" # also the default if access is omitted
```

Paths must identify independent Git checkout roots inside the workspace; aliases
use lowercase letters, digits and hyphens. `.` can refer to the workspace Git
repository, if there is one. Run `hv init` here or from a descendant directory.
`hv` finds the nearest workspace marker before falling back to single-repository
Git discovery. An explicit `HV_PROJECT` selects the project instead. A workspace
requires a Beads build with `bd init --skip-hooks --skip-agents` support.

`hv init` sets up a private Git directory for the Beads backend under
`.harness/ledger/`; it does not run `bd init` in a business repository. It does
not make the workspace root a Git repository. Workspace checkouts and proof
snapshots live under `.harness/` (Git still records its linked worktrees and
managed refs in the owning repositories). Keep this directory local; do not
commit it. Existing single-repository projects keep their own `.beads/` and
`.worktrees/` and are not migrated implicitly. Initialization locally excludes
untracked `.beads/` for a single-repository project; it does not untrack files.

Protected branch patterns can also be configured in `.harness/policy.toml` as
`protected_branches = ["prd", "feat-*"]` for all repositories or for a legacy
single-repository project. They supplement the existing agent/proof restrictions.
Workspace Git operations additionally require the expected managed checkout and
ref; a protected branch can be a *base*, not a destination. These rules do not
replace server-side branch protection.

## Work on one Epic

```text
hv need "Add a backward-compatible field" --key TICKET-42 --need-line "…" --data-line "…"
hv add <epic> --role owner --title "Add the migration" --repo migrations
hv add <epic> --role owner --title "Use the new field" --repo app --base feat-new-field
hv input <epic> --repo contracts --ref HEAD
```

`--key` is optional; creating another Epic with the same key in this ledger is
refused. A workspace Epic is a coordinator, not a writable checkout. Normally
create one direct owner per modified repository. Children inherit that owner’s
repository. A custom formula can set `hv_repo` and optional `hv_base` in an
Epic-level owner's step metadata. `--base` defaults to the repository's current
branch at planning time; its commit is recorded before dispatch. Inside a
repository subtree, existing playbooks, acceptance and merge apply unchanged.
Use `needs` for ordering across sibling repository owners. `hv_code_needs`
means Git ancestry, so it only applies within one repository.

To write to a reference repository, add its owner, then request approval from
the Epic agent session. A human answers from outside the session:

```text
hv ask "Modify only the approved contract adapter" --repo-node <owner-node>
hv answer <decision> --choice approve
```

The grant is for that lane, repository, initial base and requirement revision;
a different Epic or a new frame does not inherit it. `deny` leaves the lane
unwritable. `hv input` provides a read dependency without opening a write lane.

This is a Harness dispatch and merge gate, not a filesystem access control
mechanism. For a workspace whose agents must be prevented from writing outside
their assigned worktree, configure a trusted OS sandbox launcher:

```toml
require_sandbox = true
sandbox_launcher = ["/path/to/your/sandbox-launcher"]
```

Harness prepends this executable and its configured options to agent and proof
commands. It provides `HV_WORKSPACE`, `HV_WORKDIR`, and `HV_ROLE`; agent launches
also receive `HV_REPO`, `HV_REPO_ROOT`, `HV_HOME` and other normal hv context.
The launcher must implement host-specific isolation and fail closed itself.
Harness does not ship an OS sandbox or change Claude Code or MCP configuration.
An unconfigured workspace has only Harness-level guards; `require_sandbox`
rejects a missing launcher and disallows fake agents.

## Accept and publish

After accepting a repository owner and any declared review, the Epic agent
runs `hv merge <owner-node>`. At this boundary, `merge` registers the exact
reviewed commit as the repository's delivery; it does not merge Git objects
into another repository or push a branch.

The root proof can access detached snapshots via `HV_WT_APP`,
`HV_WT_MIGRATIONS`, and `HV_WT_CONTRACTS`. The current directory is the
`primary_repo` snapshot if included, or the first alias in lexical order if
not. Without any input it is the workspace root. Acceptance records each
actual SHA, and refuses changed deliveries. Write a proof that checks the
states that will actually run in production, including old consumers with a
new provider or expanded schema when that is an allowed intermediate state.

Set the publication order and record evidence from the actual deployment:

```text
hv release plan <epic> --order migrations,app
hv release mark <epic> --repo migrations --commit <sha> --state published --note "deployment run 321 passed"
hv release mark <epic> --repo app --commit <sha> --state failed --note "deployment run 322 failed"
```

The commands check that the combination is still accepted and predecessors
are marked published for their accepted SHA. `hv tree <epic>` shows publication
progress; success in one repository with still-unpublished repositories is
`partial`. `hv release status <epic>` shows per-repository results and whether
the acceptance proof is still current. Record a successful retry when it happens.
If release depends on another Epic in the same workspace, set `--requires
<epic>` on the plan. This is an Epic-level release gate, not a task edge between
their Beads trees. `hv` neither deploys to
an external service nor rolls one back. Keep secrets out of the evidence note.
