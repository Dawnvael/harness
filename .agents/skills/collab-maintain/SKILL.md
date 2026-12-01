---
name: collab-maintain
description: View, explain, update, remove, or suppress rules in the user's collaboration manual. Use when asked what preferences are active, why a saved preference applied, to remember or forget a preference, or to review the manual or recurring collaboration feedback.
---

# Maintain a collaboration manual

1. Run `hv collab show --details` from the task directory. Report relevant entries from `effective` or `suppressed`, with their source path and rule ID (and line when useful). For review, propose stale or redundant entries rather than rewriting the manual. Do not claim a rule caused a behavior unless it actually did.
2. Treat an instruction for the current task as temporary. If the user explicitly gives a future preference and its scope is clear, update it without a redundant confirmation. If it is inferred, ambiguous, or unclear whether it belongs globally or locally, propose the exact change and wait for agreement. Use `local` only for the selected `local.path` shown in `show`; if it is an ancestor manual and the requested scope is just this directory, do not edit the ancestor. Offer `collab-init` for this directory instead. If the target scope has no manual, use `collab-init` rather than silently creating it elsewhere.
3. Keep an existing ID when changing the same preference. For each authorized change run `hv collab edit ID --scope global|local --revision REV --operation set|remove|disable`. Take `REV` from the chosen layer in the reviewed `show` output. For `set`, add `--file -` and pipe the rule body, without its heading, on standard input (or use a private draft file). `remove` deletes a rule from that file; dropping a directory override may reveal a global default. `disable` masks a rule at that scope. Neither operation should quietly modify the other scope. If the command reports a stale revision, show the relevant new content and reconcile before retrying.
4. Reload with `hv collab show` and report the changed rule, path, and effective behavior. Use the new state in the current conversation. Do not save chat transcripts, approval history, project facts, or a hidden profile.

## Review recurring feedback

Use this path only when the user asks for a review. Use examples already in the conversation or supplied by the user; do not scan transcript files. Compare examples before proposing a rule: drop one-off corrections and narrow conflicting feedback to the scope it supports, or leave it out. Show the exact candidate wording and whether it belongs in the directory or global manual. Wait for approval before editing. Project facts and engineering constraints belong in project sources, not in personal rules.

## Examples

- "This time, skip the basics" changes this reply, not the manual.
- "For this project, assume I know the refund flow now" revises the local familiarity rule without implying the user knows other projects' refund flows.
- "Don't apply the global design rule here" masks it locally. "Remove the local override" removes the local entry and may restore the global rule; say when it does.
