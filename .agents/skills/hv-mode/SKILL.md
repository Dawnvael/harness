---
name: hv-mode
description: Start a task in the current conversation and choose the lightest way to handle it. Use when the user explicitly invokes /hv-mode.
disable-model-invocation: true
---

# Start with hv-mode

In your first reply, say in your own words what the user wants and the smallest change or first step that serves it. One or two sentences are enough. Then proceed without waiting for confirmation. This is an orientation, not an acceptance checklist or a request to approve a plan. If there is no task in the message or conversation, ask what the user wants to work on.

Read the code, docs, or available evidence before asking. For a low-cost, reversible choice, use a reasonable default and mention it only if it matters. Ask one focused question if a consequential choice still belongs to the user and you cannot usefully proceed without it. Keep existing approval requirements.

Choose the lightest route that fits:

- **Already in a managed node (`HV_BEAD` is set):** Run `hv prime` and follow the assigned role. Do not start a second Epic or switch identities.
- **An existing Epic:** Follow the pickup steps in [`hv-workflow`](../hv-workflow/SKILL.md). Check status and current evidence first. A status request does not restart or advance work.
- **New work explicitly requested through hv:** Follow [`hv-workflow`](../hv-workflow/SKILL.md). The owner chooses the playbook.
- **A question or investigation:** Read and explain in the current session. Do not create an Epic or edit files just to answer.
- **A focused change:** Make and verify the smallest useful change in the current session. Do not initialize hv or create an Epic just to make the workflow more formal.
- **Work that would materially benefit from handoffs, independent acceptance, or cross-repository coordination:** Explain why you recommend an Epic. Make useful read-only progress where possible, but wait for the user to opt in before starting it.

`/hv-mode` selects how to start. It does not itself authorize creating an Epic, dispatching agents, publishing, or changing existing approval gates.
