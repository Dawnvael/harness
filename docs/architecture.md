# Harness architecture and context handoff

`hv` is a collaboration CLI for software development agents. Users stay in their original agent session rather than issuing commands. The agent in that session invokes the CLI, relays results, and takes actions that require a human decision only with the user's authorization. Role skills guide assigned agents, playbooks specify steps and dependencies, and the Go CLI validates and executes operations. Agents make engineering judgments; the CLI does not take over the conversation or decide how to break down work.

## Implemented: state ownership

| Source of truth | Data it owns |
|---|---|
| Beads | Requirement and data statements, task tree, dependencies, human decisions, and acceptance status |
| `.harness/` | Node identity, current brief, report text, proof logs, session mappings, past attempts, and optional Epic-to-Space bindings |
| herdr-core (`hc`) | Session liveness, terminal parentage and output, and the Space layout saved by Herdr App |
| Git | Worktrees, branches, and commits |

A typical flow: `frame` freezes the requirement and data statements; `expand` creates subtasks from a playbook; `add` adds a step as needed; `spawn` dispatches work; `report` submits findings; `accept` checks the proof; and `merge` integrates the child node's changes into its parent's branch.

Machine-readable data under `.harness/` uses JSON, TOML, or fixed fields. Reports use a fixed header and free-form body. A report is an agent's claim, not an authoritative instruction. `proof.log` records what the program actually checked; it does not guarantee that the proof covers the whole requirement. See the [user guide](guide.md).

## Implemented: work map and observer API

The [work map](work-map.md) lets readers go from a project's Beads Epics to an individual requirement, its implementation steps, agent reports, and verification evidence. `hv serve` embeds the UI, and the [read-only observer API](observer-api.md) returns structured data from existing sources at each level. It does not introduce a scheduler or change any write or acceptance path. New reports link to a specific attempt, and acceptance records can show the commit verified. Legacy artifacts and aggregate logs still link only to the node.

## Reports, acceptance, and handoff

On dispatch, `hv` records the attempt ID, sequence number, and framing revision. `hv report` saves the proof input and optional body before registering the structured submission. Only after registration succeeds does it notify the parent through `hc` to check `hv receipt`. Notifications are not a message store and do not determine acceptance. Unsubmitted files and reports from earlier attempts are not inputs for the current attempt.

- Beads records the current attempt, structured submission, acceptance result, and artifact fingerprints. New submissions do not store free-form report text, raw commands, or logs in Beads. The proof input and report are stored separately under `.harness/agents/.../runs/<attempt-id>/` and require the appropriate read access. The complete `proof.log` must still be written successfully. Existing project policies still apply to work descriptions and proposals to change the framing.
- Acceptance uses the current attempt and framing revision. The conductor still reruns commands or checks evidence. An accepted `hypothesis` remains pending verification. Parent nodes read the corresponding protected proof inputs from accepted child attempts rather than putting commands in the ledger. When a code-writing node is merged, the candidate SHA must match the accepted SHA. If a review is required, it must cover that same SHA.
- Dispatch follows explicit prerequisite edges and loads only accepted outputs. Claims and check findings are required materials: dispatch pauses if they cannot be read. It does not automatically concatenate unrelated sibling reports, failed-attempt bodies, or supplementary notes. When `prime` sees that the framing has changed, it no longer prints the stale brief.
- `rework` is a separate handoff for a rejected technical review, not an accepted prerequisite. The direct owner selects a rejected checker attempt tied to the current worker attempt. A reference and fingerprint are stored on the worker; the worker and the returning checker read the original findings from the protected file. A new worker attempt needs fresh reviews, even if the commit is unchanged.
- Legacy `report.md` files and archives remain viewable with permission, but are not automatically promoted to new acceptance inputs. Keep historical acceptance records as they are. Redispatch unaccepted tasks, and recheck or replan steps that depend on required outputs from legacy records or an earlier framing revision.

This is not a substitute for encryption or access controls. Beads metadata and the corresponding files must satisfy the organization's storage, access, and synchronization policies. The UI does not open report bodies by default. There is no complete attempt history API, and file timestamps are not used to infer history.
