# hv work map

**Start from a requirement, not from how busy an agent looks.** The work map shows how a requirement was broken into verifiable units, why they proceeded in that order, and what evidence supports the result. Think of the project as a planet and its Epics as regions you can enter. Each region has an implementation route whose stops link to concrete work and evidence. The planet is a navigation metaphor, not a requirement for a 3D scene.

## Three levels of detail

| Level | User's question | Default view | What a click opens |
|---|---|---|---|
| **Project overview** | What requirements are active in this project? | One entry per Beads `hv:need` Epic, with the title or requirement statement, the main blocker, or an item needing attention. The default is active work, without every task and session drawn on the same map. Epics connect only if an explicit dependency exists. | The implementation map for that Epic |
| **Epic implementation map** | What did we do to meet this requirement, and why did this step come first? | Starts from the frozen requirement and data statements. Shows recorded design, checks, implementation slices, and integration relationships. Favors meaningful titles over `worker-3` or `unit-1`. Complex slices collapse into a stop that retains summaries such as accepted, blocked, or awaiting integration. | A slice's own map, deeper levels, or a specific node |
| **Node detail / workbench** | What was assigned, what happened, and why was it accepted? | Shows task scope, upstream input, and expected proof first; then the agent report, review target, parent acceptance, and recorded evidence. Sessions, personas, and attempts are context, not substitutes for outputs. | An upstream node, review target, decision, or evidence. Live observation is opt-in. Saved materials remain readable offline. Terminal output is not part of the map. |

The map is the primary view; the table or outline offers equivalent navigation with search and keyboard access. Every Epic and node has a stable link. When expanding a subgraph, focusing on upstream or downstream work, or returning to the parent view, preserve the reader's position. Refresh status labels without unnecessarily rebuilding the layout. Use a legend, line styles, labels, and icons to distinguish relationships and states without relying on color or hover alone.

## An end-to-end example

Consider "Support coupons at checkout." The business names are illustrative; the flow comes from the built-in [`feature`](../playbooks/feature.formula.toml) and [`slice`](../playbooks/slice.formula.toml) playbooks:

1. Open the Epic from the project overview. The requirement statement is "Apply one coupon per checkout," and the data statement is "The `coupons` table is authoritative." The map shows Design, Check design, and a first slice for calculating the discount. If the design report mentions displaying why a coupon is unavailable but no `hv add` has recorded that step, it remains a plan in the report, not a dispatched node on the map.
2. Expand the discount calculation slice to see Claim, Check, Implement, and Review. The review also points to the implementation node as its review target. That relationship is separate from the prerequisite edge. Implementation may be accepted even when integration is waiting for the corresponding review. The UI should make the reason discoverable.
3. Open Implement to see what the report claims, what proof was required, and what the conductor actually checked. Follow an exact commit reference when one is available. Keep historical rejections apart from the current submission. If the parent accepted a deferred hypothesis, show that its proof is still pending, not that the hypothesis was confirmed. Returning from the evidence should preserve the reader's place in the slice and Epic.

The test is whether **someone who did not execute the work can get from requirement to evidence and explain which part of delivery it supports**. Opening a node to see a terminal is not enough.

## What the map does and does not show

### Containment is not execution order

- **Containment:** An Epic contains slices, and slices contain steps. Express this through grouping and drill-down, not timeline arrows.
- **Dependencies:** Draw prerequisites toward their dependents. Within a level, prioritize explicitly recorded edges; keep them after acceptance so readers can see why later work followed. Unresolved dependencies are only a subset of the full graph. Show parallel branches side by side without guessing an ordering from names, timestamps, or placement.
- **Reviews and decisions:** Link a review to its target. Attach a human decision to the node that raised it and make it clickable as a blocker. Avoid drawing every association at once; reveal relevant paths when a node is selected. Highlight an actual blocker chain, but do not infer completion percentage, duration, or a critical path from counts of nodes.
- **Evidence:** A report is an agent's claim, a proof log records a check the conductor actually performed, and a merge integrates a deliverable. Link each to what is known. Say when a specific attempt or framing cannot be established rather than inferring an edge from file names or similar text.

### Progress is not a single indicator

The map highlights one useful status, such as "Waiting for a prerequisite," "Waiting for a human decision," "Accepted, waiting for review," or "Integrated into parent." The outline and node detail explain why. Detail separates ledger status, session liveness, submission, acceptance, and integration. If the `hc` connection fails, session status becomes unknown; the route and evidence do not disappear. Rejected or discarded work remains traceable where records exist, but is not a valid deliverable or verified result.

## What the available data supports

| Map content | Source and limits |
|---|---|
| Project, Epic, slices, steps, review targets, blockers, and decisions | Beads provides `hv:need`, `hv:node`, parentage, dependencies, `hv_target_bead`, and `hv:decision`. The query path must retain **cleared** dependencies, not just active blockers. |
| Requirement framing and task scope | Frozen requirement and data statements, titles, and descriptions. Unrecorded slices in a plan do not become map nodes. |
| Outputs and verification | For new nodes, Beads supplies the current attempt, submission, and acceptance; the verified Git SHA can be shown. Report text is stored per attempt, while `proof.log` is still a node-level aggregate. Legacy archives cannot automatically be linked to a new attempt. `hv_merged` records integration, not the exact merge commit. |
| Who is doing the work and whether they are online | Roles, personas, `hv_taken_by`, `runtime.json`, and `hc`. The map can show the current mapping and saved artifacts; it cannot reconstruct every agent run or infer a stall from terminal silence. |

The current model supports a **delivery route**, but does not establish which slices, commits, and proofs cover each individual behavior in a requirement. If that level of traceability becomes useful, let owners link each slice to an explicit behavior or acceptance criterion and carry stable references through submission, acceptance, and integration. Add those relationships where needed rather than creating a separate task ledger or substituting summaries for evidence.

## Usage and further work

From an initialized project, run `hv serve`, open the printed address, and enter the access token. Open an Epic, expand a slice, and select a work node. Switch to Outline for a clearer view of relationships within a level. Start with `--show-evidence-text` to opt into bounded excerpts after opening a material. See the [observer API](observer-api.md) for startup and layered queries.

For a cross-project entry point, register each initialized project with `hv project add [directory]`, then run `hv serve --global` from any directory. **All work** shows active and closed Epics grouped by project or workspace. Narrow it by search, project, or ledger status when you want to. Returning from an Epic restores the directory filters, project groups, and scroll position. This is a directory of ledger records, not an inbox, a task dispatcher, or a view of untracked conversations.

The path is **global directory (optional) → project-scoped Epic → slice → work node → current submission and acceptance evidence**. New records have an attempt ID, framing revision, and the verified commit when applicable. A complete attempt timeline, exact integration commits, push refresh, terminal streaming, and cross-project runtime discovery are not current guarantees. See [shared architecture and terminology](mental-model.md).
