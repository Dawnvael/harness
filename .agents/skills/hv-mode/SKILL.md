---
name: hv-mode
description: Start a task with the smallest workflow that can verify it. Use only when the user explicitly invokes /hv-mode.
disable-model-invocation: true
---

# Start with hv-mode

In your first reply, say in your own words what the user wants and the smallest change or first step that serves it. One or two sentences are enough. Then proceed without waiting for confirmation. This is an orientation, not an acceptance checklist or a request to approve a plan. If there is no task in the message or conversation, ask what the user wants to work on.

Read the code, docs, or available evidence before asking. For a low-cost, reversible choice, use a reasonable default and mention it only if it matters. Ask one focused question if a consequential choice still belongs to the user and you cannot usefully proceed without it. Keep existing approval requirements.

## Choose the smallest workflow that can verify the result

1. **Already in a managed node (`HV_BEAD` is set):** Run `hv prime` and follow the assigned role. Do not start a second Epic or switch identities.
2. **Working on an existing Epic:** Follow the pickup steps in [`hv-workflow`](../hv-workflow/SKILL.md). Check status and current evidence first. A status request is read-only; advance work only when the user asks for it and the next action is allowed.
3. **Explicit request to use hv for new work:** Follow [`hv-workflow`](../hv-workflow/SKILL.md), even for a small task.
4. **Work that needs verification or coordination beyond the current session:** Use [`hv-workflow`](../hv-workflow/SKILL.md) when any of these applies:
   - A consequential decision about behavior, data meaning, or sequencing needs independent verification, or the user specifically asks for independent acceptance.
   - Later stages depend on earlier results that must be accepted separately, or work must be handed off with recorded evidence and a reproducible check.
   - Changes in multiple repositories must be coordinated and verified together.
5. **Otherwise, work in the current session:** Read and answer ordinary questions without editing files. Make focused changes and directly verify the user-visible result. Do not run `hv init` or create an Epic just to investigate or make a routine edit.

Judge by what must be verified, not by the number of files, lines, or agents. A local fix with a direct regression test stays local; a one-line rounding change that needs an independent check of the settlement rule goes through hv. A cross-repository change that needs a compatibility check across both repositories goes through hv as well. If a qualifying condition becomes clear during investigation, switch to hv before proceeding with the affected work. The owner chooses the smallest suitable playbook (`slice` for a unit-sized change).

An explicit `/hv-mode` invocation authorizes starting an Epic and routine dispatch for that task when the hv criteria apply. State why you are taking that route and proceed without asking again whether to use hv. Honor explicit user limits and all existing approval gates, including framing decisions that require user input, touching real data, publishing, and merging into main. If a prerequisite is missing, name it rather than silently bypassing the required verification.
