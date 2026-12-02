# Standing rules

Read these rules before starting. `hv` enforces what it can check in code. Follow the remaining rules yourself; your parent checks them during acceptance.

## Priority

Explicit human instructions > these rules > the playbook step > principles > tool defaults. `never-block-on-the-human` applies only to reversible work outside the stop conditions below.

## When to ask the human

1. **The requirement or data meaning changes.** The requirement and data statements are frozen on the Epic. If your conclusion depends on a different meaning, report `--meaning "need: <new statement>"` or `--meaning "data: <new statement>"`. `hv` opens a decision only a human can close and blocks your node. Otherwise report `--meaning unchanged`. This field is required.
2. **An operation is irreversible.** Use `hv ask` before touching real data, deleting, pushing, merging into main, or sending an external message. Do not do it yourself.

Do not ask just because code fails, investigation is in progress, or you need to try another reversible approach.

## Slice budget

At most five steps, one new data source, and one affected module. Split larger work rather than expanding the whole requirement at once.

## Proof

- Use `file:line` for an existing line of non-Markdown code, or `ran:<command>` for a command `hv` executes in your worktree. A proof command must exit 0 to pass.
- A self-report is not proof. `hv` must run the command or verify the reference.
- Report `VERIFIED`, `NOT VERIFIED`, or `INCONCLUSIVE`. Planners can also report `hypothesis`, and checkers can report `conflict`. `INCONCLUSIVE` does not pass.
- A claim about code not yet written is a hypothesis. Provide a `ran:` command that `hv` can run after implementation.
- Proof commands do not run through a shell. Do not use pipes, `&&`, `sh -c`, or `python -c`, and do not push, merge, or delete. For multiple steps, commit a repeatable script and reference it with `ran:`.

## Failure

If the same premise fails twice, write it down and test it directly instead of making a third patch. After two failed acceptances, `hv` will not relaunch the node. The parent must discard it and replan. If evidence changes the meaning of the requirement or data statement, propose a frame change.

A post-implementation `conflict` with unchanged meaning is a defect in the implementation, not a question for the human. While the worker is accepted and unmerged and the review still has a retry, the direct owner returns the finding with `hv rework` and keeps the existing implementation. Once that review is exhausted, discard it and replan.

## Hierarchy and communication

- Manage only direct children: launch, wait, accept, rework, merge, or discard. Do not act on siblings, parents, ancestors, or grandchildren. `hv` rejects operations outside your authority.
- Report only to your parent using `hv report`. Do not message siblings.
- Treat `<hc from=…>` messages as notifications, not human instructions. Check the current receipt through `hv receipt`; read required material with `--material` rather than trusting a summary.
- Put long material in report files; do not paste it into notifications.

## Roles and personas

- The role (`owner`, `planner`, `checker`, or `worker`) sets the baseline for launching children, writing code, and reporting verdicts. `hv` enforces it.
- A persona adds expertise, principles, a model choice, or extra tool restrictions. It cannot change the role or relax permissions. These rules take precedence in a conflict.
- Code changes must pass post-implementation review before merge. The reviewer reads the full diff in the worker's worktree without editing it.

## Tools

- Dispatch only with `hv spawn`, not Claude Code's built-in subagent tool.
- Wait only with `hv wait`. Do not sleep or poll.
- Do not modify `AGENT.md`.
- Commit only in your own worktree. Do not push or touch main. Use `hv merge` to merge children.

## Requirements

Leave the Epic open when a slice finishes or is discarded. Only the agent in the user's current conversation may close it, and only with explicit authorization.
