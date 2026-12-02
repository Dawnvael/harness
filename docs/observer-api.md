# hv work map: data and read-only API

This document defines the [work map](work-map.md) read model, HTTP contract, and implementation boundaries. The goal is to drill from **project → Epic → implementation node → evidence**, not to put every runtime observation in one table. This is the current v1 interface for `hv serve`.

## 1. Component responsibilities

| Component | Owns | Does not do |
|---|---|---|
| Existing `hv` commands | Record work, dispatch, submit reports, accept, and integrate. Existing authority checks, write locks, and human decisions still apply. | Change the workflow when the UI starts or wait for UI confirmation. |
| Source adapters | Query Beads for a fixed project, read narrowly scoped files, and query the selected `hc` instance. Enforce timeouts, cancellation, and error classification. | Interpret UI state or expose raw subprocess output, filesystems, or complete metadata to clients. |
| Map queries | Assemble typed `Overview`, `NeedGraph`, `NodeDetail`, and `Evidence` results. Define direction, availability, and derived state in one place. | Execute workflow commands, write the ledger, or invent missing nodes or results. |
| HTTP and frontend | HTTP handles authentication, routing, parameters, and DTO encoding. The frontend handles layout, collapse, search, navigation, and reading order. | Give HTTP a writable `Engine` or have the frontend derive acceptance from Beads labels, close reasons, or proof text. |

The `internal/harness` read model depends on narrow interfaces. `internal/observerweb` depends only on read operations such as `Overview(ctx)` and `Need(ctx, id)`. Adapters reuse project discovery and Beads types, run time-limited `bd --readonly list` queries, and supplement them with `dep list` when necessary. They do not call `bd show`, which changes the last-viewed record, or read the Beads database directly. Epic lookups use exact IDs. Node and evidence lookups batch the requested Epic and node, then verify membership through the actual parent chain against live ledger data. The UI does not change existing CLI output or agent skills.

Start `hv serve` explicitly. In single-project mode, it binds to one initialized project. Starting from a worktree uses standard CLI project discovery. In global mode (`hv serve --global`), it reads registered projects without using the current directory. Either mode binds runtime observations to the `hc` instance selected at startup (for example, through `HC_SESSION`). Project labels do not let the service discover sessions across `hc` instances. Stopping the service neither changes workflow state nor interrupts agents. There are no HTTP endpoints for dispatch, answers, tool calls, acceptance, or merges. The service does not query `hc` by default. With `--runtime`, opening a node with a session mapping queries `hc`, which may start its core depending on the installed version.

Run `hv serve` and open the printed address in a browser. Enter the access token, or use the value you supplied through `HV_SERVE_TOKEN`. `--listen` defaults to `127.0.0.1:8787`. API clients send `Authorization: Bearer <token>`:

```bash
curl -H "Authorization: Bearer $HV_SERVE_TOKEN" http://127.0.0.1:8787/api/v1/overview
```

`--show-evidence-text` allows readers to open a bounded excerpt of up to 16 KiB of source content: a report header and body, or the end of a proof log. By default the service does not open report bodies or logs. It reads the current verdict, proof type, and acceptance result from the ledger; on legacy nodes, the ledger provides a historical summary only. Both optional flags can be left off to view the map.

## 2. Data, sources of truth, and traceability

| Concept | Authoritative source | Read boundary |
|---|---|---|
| Project, requirements, and work nodes | `.harness/project.json` identifies the project; Beads `hv:need` Epics and `hv:node` entries identify work. The ledger's parent-child relations define hierarchy. | DTOs omit the project path. Prove Epic membership through the actual hierarchy, not an ID prefix. A slice is a recorded child or group, not mere plan text or a type guessed from a title. |
| Current framing and scope | Epic `hv_frame_need`, `hv_frame_data`, and `hv_frozen`, together with node titles, descriptions, and proof requirements. | This is the **current** framing and may differ from the framing at dispatch. Do not assert that historical framing matches if no revision exists. |
| Prerequisites, review targets, and human decisions | Beads dependencies, `hv_target_bead`, and `hv:decision` items and the nodes that raised them. | Closed prerequisites remain in the route. The review target is not the dependency itself. Cross-Epic prerequisites are external references; do not automatically expand or read them. |
| Session and assignee | `.harness/` `runtime.json` mapping, Beads `hv_taken_by`, and live project sessions from `hc`. | Only `hc` confirms liveness. Taking a child step does not create a new session. Online does not mean invoking tools. Terminal addresses and session IDs are not exposed. |
| Agent's claim | Beads `hv_submission` matching `hv_attempt`; report body stored separately. The old `hv_verdict` field is a historical summary. | Do not infer a submission from a file. Submitted does not mean accepted. |
| Verification, acceptance, and integration | The matching Beads acceptance record, including the verified commit when available; `proof.log` holds complete check output. | Acceptance still requires the child to be closed or the root to have its acceptance label. Integration into the parent does not mean merged to the main branch. |

### Relationships and identity

- `need_id` and `node_id` are stable ledger IDs. The Epic and root node share an ID; there is no second root task. `parent_id` means containment only and is `null` for the root.
- `relations` contains typed edges. `requires` goes from the dependent to the prerequisite node or decision, with `gate: waiting`, `clear`, or `unknown`. The UI can draw arrows from prerequisite to dependent for readability without changing the API direction. `reviews` goes from the review to its target; `raised_by` goes from a decision to the node that raised it. Endpoints carry `kind` and `id`. Unresolvable and external references retain their IDs but cannot be expanded.
- **Active blockers derive from `requires` edges marked `waiting`.** There is no separate `blocked_by` source of truth. A closed prerequisite can clear a gate without being accepted. Keep gate state and acceptance separate. If dependency or endpoint data is unavailable, mark it incomplete or unknown rather than claiming a node is ready to dispatch.
- New `current-report` records return an attempt ID. `archived-report-N` is a legacy archive, and `proof-log` still summarizes the node. The endpoint does not query arbitrary attempt IDs and does not treat evidence text or file timestamps as acceptance records.

### Status has multiple dimensions

| Field | Meaning |
|---|---|
| `ledger_status`, `disposition` | The raw ledger status and the node's normal, exhausted, discarded, or unknown disposition. Check the node, close reason, and ancestor chain for a discard; only the root of a discarded subtree may be labeled. |
| `acceptance` | `pending`, `accepted`, `hypothesis_deferred`, `rejected`, or `unknown`. Root acceptance uses `hv:accepted` and does not require closure. A child must have a record from `Accept`, not merely be `closed`. A deferred hypothesis is not confirmed. Do not call it verified without an exact binding. Show discard status before past acceptance without erasing historical evidence. |
| `integration` | `merged_to_parent`, `not_recorded`, `not_applicable`, or `unknown`. Missing `hv_merged` does not prove Git never integrated the change. Known review blockers can be shown, but the map is not the preflight for `hv merge`. |
| `report.availability` | Availability of source material, not submission or acceptance. New `submission_state` and `attempt_number` values come from the ledger. Legacy `last_recorded_verdict` is a historical summary only. |
| `runtime.state` | `live`, `not_live` (successful query with no live match for the current mapping), `unassigned`, `taken`, or `unknown` (source unavailable or mapping absent or contradictory). `started_at` refers only to the mapping. Offline does not imply failure. |

A prominent status hint should be traceable to a source, such as `waiting_for_decision` with the decision ID. It guides reading, not execution. Project and Epic views do not query every live session or estimate progress from a count of nodes.

## 3. HTTP routes by level

`GET /api/v1/session` reports whether the authenticated server is in global mode. In global mode, `GET /api/v1/projects` returns per-project groups with registry key, display name, mode, read state, and Epic summaries from all ledger statuses. It does not query decisions, nodes, evidence, or the runtime. A failed project is marked `unavailable`; a cached fallback is marked `stale`. This is not a single atomic snapshot across projects. `GET /api/v1/projects/{project_key}` returns only the label and mode for that registered project. Neither route exposes absolute paths.

Global mode mounts the Epic, node, decision, and evidence routes below under `/api/v1/projects/{project_key}` instead of `/api/v1`. An Epic ID alone is not sufficient to identify work across projects. The original `/overview` is single-project only. The global directory loads on entry and on **Refresh**, not on the node polling interval.

The following are `GET /api/v1/...` routes. Successful responses return allowlisted fields only. Lists are deterministic, but their order does not encode time or dependencies. There are no coordinates, colors, or collapse settings in the API.

| Route | Returns | Does not return or read |
|---|---|---|
| `/overview` | `project: {id, name}` and `needs[]` for open Epics: IDs, titles, available requirement statements, ledger summaries, and decision hints. | Does not traverse Epic descendants or query `hc`, reports, or Git per node. No project-wide search for closed Epics. |
| `/needs/{need_id}` | `need` with frozen framing, flat `nodes[]`, `relations[]`, `decisions[]` summaries, and structural completeness. Direct links can open closed Epics and their closed tasks. | Does not return report bodies, raw logs, or diffs, or read node materials en masse. Unrecorded slices are not inferred from design reports. |
| `/needs/{need_id}/nodes/{node_id}` | Task scope, expected proof, state, assignee, current session observation, direct dependency and review references (`kind: reference`), and an evidence catalog of handles and types. See the Epic map for relationship types and reverse edges. | Does not read all materials for the Epic, return full terminal buffers or Git history, or infer exact attempts or commits from old logs. |
| `/needs/{need_id}/nodes/{node_id}/evidence/{key}` | For an opened material, typed report metadata plus a bounded excerpt, or an excerpt of the node's proof log, with markers such as `truncated`. | `key` is not a path. No arbitrary files, commands, commits, or log search. The map does not auto-load bodies. Raw excerpts require explicit enablement; structured report fields and ledger acceptance remain available without them. |
| `/needs/{need_id}/decisions/{decision_id}` | Decision type, source node, and open or closed status. Framing decisions may show recorded old and proposed values to explain the blocker. | No answer action. Closure does not imply adoption. Does not pass through the Beads decision body, which may contain local paths. |

For example, the implementation may be closed while the review remains open (other fields omitted):

```json
{
  "nodes": [
    {"id": "app-a1.3.3", "parent_id": "app-a1.3", "title": "Implement discount calculation", "acceptance": "accepted", "integration": "not_recorded"},
    {"id": "app-a1.3.4", "parent_id": "app-a1.3", "title": "Review discount calculation", "acceptance": "pending"}
  ],
  "relations": [
    {"type": "requires", "from": {"kind": "node", "id": "app-a1.3.4"}, "to": {"kind": "node", "id": "app-a1.3.3"}, "gate": "clear"},
    {"type": "reviews", "from": {"kind": "node", "id": "app-a1.3.4"}, "to": {"kind": "node", "id": "app-a1.3.3"}}
  ]
}
```

### Responses, freshness, and errors

- Successful or degraded reads return `data` and `meta`. `meta.observed_at` is the assembly time, not a globally consistent snapshot time. `meta.sources` includes only queried sources, their `fresh`, `stale`, or `unavailable` state, and when each was last read successfully. Graphs also provide `structure_complete` for hierarchy and `relations_complete` for edges. A complete empty list means no results; an incomplete empty graph does not establish that there are no dependencies.
- The UI polls only the current view (initially every 3–5 seconds for active views). The backend coalesces requests by project and scope, reuses brief in-memory snapshots, and caps subprocess duration, concurrency, output, and overall query time. Node detail can match the current node against a project `hc` snapshot without guessing by terminal name. Excerpts are read on demand and are not cached long-term. HTTP does not hold the workflow write lock for extended periods.
- A degraded source affects only its data. If `hc` or report material cannot be read, validated ledger data can still return `200` with the affected state unknown. If Beads is unavailable and no snapshot exists for that scope, return `503`; when reusing an old overview or map, retain its observation time and mark it stale. Evidence lookup fails closed if live ownership cannot be established; the stale map does not authorize access. A graph returns at most 400 nodes; incompleteness is explicit, never silent truncation or a misleading empty graph.
- Invalid IDs or handles return `400`, unauthenticated requests `401`, and confirmed missing, mistyped, or out-of-Epic resources `404`. Do not invent a `404` when the source cannot confirm it. A valid evidence resource can return `200` with `excerpt.state: disabled` if text is off, or `unavailable` when enabled but unreadable. Neither returns the body. Errors use stable `error.code` values without subprocess stderr, paths, or stacks. Unsupported methods return `405` and do not trigger workflow actions.
- Cross-source changes are not atomic. `spawn` writes the ledger, opens a session, then saves the mapping. An unconfirmed correlation is `unknown`. Polling differences are not event records. If SSE is added, use it first to invalidate snapshots; a replayable timeline has to be captured at the action source.

## 4. Local access and artifact security

- Bind to loopback only. No `0.0.0.0`, LAN access, or reverse proxy. Validate `Host`, serve the page from the same origin, and do not enable cross-origin access. The API requires its own bearer token, not model credentials. Keep tokens out of URLs, logs, and browser persistent storage. Responses use `Cache-Control: no-store`.
- Constrain ID length and characters before reaching adapters. Query exact IDs and check type and ownership. Do not accept IDs that look like options, paths, or caller-supplied commands. The server resolves fixed handles to allowlisted files beneath the node directory and rejects symlinks and traversal. Neither `hv_home` nor HTTP parameters define the trusted root, and a string prefix is not an adequate filesystem boundary.
- Return only allowed fields. Do not expose terminal addresses, session IDs, absolute paths, environment variables, prompt files, internal reasoning, or entire logs. Only public parts of structured proof data, such as type, are included by default. Even local reports and logs can contain secrets or local paths. Enabling excerpts provides access, **not automatic redaction**. Render escaped plain text without executing HTML, ANSI control sequences, or instructions in links.

## 5. Verification and extensions

- Beads 1.3.4 `list --all` has been verified to return closed children, close reasons, and original dependency edges. If the backend returns only a dependency count, supplement the query within its bounds. Mark incomplete results explicitly rather than treating `blockers()` as the complete edge set. A backend must support `--readonly`; the service does not fall back to writable mode.
- `go test -race ./...` covers authentication, exact Host validation, degradation, relationships, ownership, and artifact boundaries. `HV_BD=/path/to/bd go test -tags integration -run '^TestNativeWorkflow/need_map$' -count=1 ./cmd/hv` uses real `bd` and `hc` with a Go fake agent. It checks the `feature` and `slice` routes through proof, preserved prerequisite edges after clearance, pending review and human decisions, rejection of cross-Epic evidence reads, and unchanged last-viewed records.
- To show which nodes, runs, and commits prove each acceptance criterion, add explicit references to those criteria. New records already link attempts, framing revisions, submissions, and verified commits; legacy records remain readable without those bindings. Terminal output, Git diffs, and a replayable timeline are outside the current interface.
