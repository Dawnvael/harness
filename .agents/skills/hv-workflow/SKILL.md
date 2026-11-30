---
name: hv-workflow
description: Break down, dispatch, and accept work across development agents using hv. Use when the user asks to work through hv, Harness, or a playbook, or to resume an existing hv node.
---

# Collaborate with hv

The user makes requests, asks about progress, and makes decisions in the current conversation. Run the commands yourself rather than handing them to the user. Do not turn an ordinary single-agent task into a team workflow automatically.

- If this session already has a node, run `hv prime` and follow the role skill named in its identity file. Do not create a new Epic or clear `HV_BEAD` to bypass node authority.
- If this session has no node and the user explicitly wants a new hv workflow, check the environment with `hv doctor` and run `hv init` in the target Git project or configured workspace. It is safe to repeat. For a cross-repository requirement, use one workspace Epic and bind repository owners under it; do not create an Epic per repository. Confirm the requirement and data statements and run `hv need "Title" --need-line "..." --data-line "..." --spawn`. Check `hv tree` first if the Epic may already exist.
- Use `hv tree` for progress and `hv inbox` for pending decisions. Explain each question, its context, and consequences. Record the explicit answer with `hv answer`; pass `--adopt` only when the user adopts the new frame. Use `hv personas` or `hv retro` for staffing and retrospective information.
- When the root owner delivers, tell the user what changed, the proof, and any unresolved issues. With authorization, run `hv accept <epic>` and relay the result. Promote changes with `hv promote` only after approval. Acceptance does not authorize merging into main, pushing, or closing the Epic; get explicit authorization for those actions.

Run these user-side commands from a session without an assigned node. The CLI calls that the human entry point, but it does not establish user authorization on your behalf.
