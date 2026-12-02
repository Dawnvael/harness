---
name: hv-workflow
description: Break down, dispatch, and accept work across development agents using hv. Use when the user asks to work through hv, Harness, or a playbook, to resume an existing hv node, or to check or pick up an Epic by ID.
---

# Collaborate with hv

The user makes requests, asks about progress, and makes decisions in the current conversation. Run the commands yourself rather than handing them to the user. Do not turn an ordinary single-agent task into a team workflow automatically.

- If this session already has a node, run `hv prime` and follow the role skill named in its identity file. Do not create a new Epic or clear `HV_BEAD` to bypass node authority.
- Start a new Epic only when the user explicitly asks for an hv workflow or invokes `/hv-mode` for a task that meets its hv criteria. Do not ask again whether to use hv in either case. If the work may already have an Epic in this project or workspace, check `hv tree` and use the pickup steps below before creating another.
- Use `hv tree` for progress and `hv inbox` for pending decisions. Explain each question, its context, and consequences. Record the explicit answer with `hv answer`; pass `--adopt` only when the user adopts the new frame. Use `hv personas` or `hv retro` for staffing and retrospective information.
- When the root owner delivers, tell the user what changed, the proof, and any unresolved issues. With authorization, run `hv accept <epic>` and relay the result. Promote changes with `hv promote` only after approval. Acceptance does not authorize merging into main, pushing, or closing the Epic; get explicit authorization for those actions.

Run these user-side commands from a session without an assigned node. The CLI calls that the human entry point, but it does not establish user authorization on your behalf.

## Frame and start a new Epic

Ground the requirement and data statements in the user's words, code, or docs. If a different reading would change what gets built, what data it uses, or what counts as done, show the plausible readings, give one concrete case that tells them apart, and recommend a pair of statements. Ask only for the decision the evidence cannot settle. If the user's request already settles both statements, do not add a confirmation round.

Once the statements are clear, run `hv doctor` and `hv init` in the target Git project or configured workspace, then `hv need "Title" --need-line "..." --data-line "..." --spawn`. Use one workspace Epic for cross-repository work and bind repository owners beneath it. These flags freeze the statements at creation; for an already frozen Epic, use the existing human framing decision rather than silently replacing them.

## Pick up an existing Epic

Start with a read-only check in the Epic's project or workspace. Use the Epic ID the user gave; if there is no ID, use `hv tree` to find it. If more than one Epic matches, ask which one. Do not initialize, create, dispatch, or advance work just to reconstruct its state.

1. Use `hv tree <epic>` to identify the relevant nodes and pending decisions. Use `hv inbox` for decision details if needed; report only decisions for the selected Epic.
2. Use the work map (`hv serve`) to read the current requirement and data statements and inspect the relevant node details. Check the attempt, frame freshness, verification, and integration separately. `closed` or `VERIFIED` in the tree is not enough: a deferred hypothesis is unverified, and `frame_stale: true` means an old acceptance does not prove the current frame. Use `hv receipt <epic>` for the root if needed; child receipts are for the node or its direct parent. If a commit's integration matters, check it against the relevant Git ref. If a source is unavailable, say what remains unknown rather than inferring it from a status label.
3. Report the goal and data source, what is verified now (with node or commit references), what is blocked and who owns the decision, and one concrete next step. Consult a prior conversation only if a missing rationale matters and the user identifies the session; treat it as background, not proof of current state. A request for status is not authorization to resume a node or take a gated action.
