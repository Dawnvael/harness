# Personal collaboration manual

Use a personal manual to tell an agent how to work with you: what you already understand, how you prefer to make decisions, when to challenge an assumption, and how much to report. This works in normal conversations without `hv-workflow`, `hv init`, Beads, or herdr-core. Keep `hv` on `PATH`; the three skills use its local parser and editor, not the workflow engine.

## Install in Claude Code

```sh
hv install-skills "$HOME/.claude/skills"
```

Start a new session after installing. The agent can discover `collab` from its skill description when it would help with the conversation. Use `/collab` to invoke it directly. Installation does not add startup instructions or change `CLAUDE.md`. For another host, install into its user skill directory.

**Upgrading from `--enable-collab`:** The flag was removed. If a previous installation added a block between `<!-- hv:collab:start -->` and `<!-- hv:collab:end -->` in `CLAUDE.md`, remove that block to stop requiring the skill at the start of every session. Installation leaves the old block untouched. The installer also skips existing skills that differ; review and back up those copies before replacing them with the bundled versions. This does not change your manuals.

| Skill | What it does |
|---|---|
| `/collab-init` | Interviews you, proposes a draft, and writes it after you confirm. Run it in the directory where the manual should live; use `/collab-init --global` for cross-project defaults. It won't overwrite an existing file. |
| `/collab` | Reads the effective manual, then applies the relevant instructions to the current question. It does not write a generated `SKILL.md` or need a separate model call. |
| `/collab-maintain` | Explains which rules apply and where they came from. Use it to add, change, remove, or mask an inherited rule in a directory. Changes require an explicit long-term instruction or confirmation; one-off feedback stays in the conversation. |

A manual describes how you want to collaborate and which topics need more or less background. Keep project and business facts in their usual sources, not in the manual. Loading `collab` does not require the agent to ask a question or report routine work.

You can ask `/collab-maintain` to review recurring feedback from examples in the current conversation or examples you provide. It proposes the exact rule and its scope without searching old chats. Repeated feedback is grounds for a proposal, not permission to save it.

Assigned `HV_BEAD` agents do not load personal manuals. Personal preferences are not authorization to publish, modify real data, or bypass any other approval. Files are stored locally, but relevant content is read into the user-facing agent's context; do not put secrets or sensitive information in a manual. The skills do not copy manuals into work briefs, Beads, or reports.

## Files and precedence

```text
<HV_DATA_HOME>/collaboration/manual.md         # user defaults
<invoking directory>/.harness/collaboration/manual.md
```

`HV_DATA_HOME` defaults to the operating system's user configuration directory plus `hv`. For local rules, `hv collab show` starts at the actual working directory and chooses the nearest manual, bounded by the enclosing workspace or Git checkout. In ordinary directories it searches ancestors as far as the home directory when inside it, or below the filesystem root otherwise. A nearer manual replaces the *entire directory layer*, not just the matching rules of its ancestor. Global rules still apply. Initialize in the project root for project-wide notes, or in a subdirectory for that subtree. This lookup does not use `HV_PROJECT`.

Directory manuals are personal, not team policy. Inside Git, initialization ensures the file is ignored (if needed, by creating a private `.gitignore` in the manual's directory); the reader refuses to use a tracked manual. Do not force-add it. Use normal project documentation for shared rules.

A manual is UTF-8 Markdown with an optional title and `## rule.id` headings. Use lowercase ASCII IDs with dots or hyphens and one independently editable rule per heading. For example:

```markdown
# My collaboration manual

## architecture.order
Give your recommendation first, then explain the trade-offs.

## context.rollout
I know the product goals but not this project's deployment pipeline.
Explain the rollout and its downstream effects before asking me to choose.
```

A directory rule replaces the global rule with the same ID. Other global rules are inherited. A body consisting only of `disabled: true` suppresses that ID; removing the directory entry restores inheritance. Your current explicit request takes precedence over saved preferences. Duplicate IDs or malformed files are reported rather than silently merged.

## CLI and diagnostics

- `hv collab show` prints the effective rules (with source path and line), suppressed IDs, and both manual locations and revisions. Add `--details` to inspect each layer's rules even if shadowed.
- `hv collab init [--global] --file FILE` creates a manual from approved Markdown. `--file -` reads stdin.
- `hv collab edit RULE --scope global|local --revision REV --operation set|remove|disable` updates one rule. For `set`, add `--file FILE` containing only the rule body (`-` for stdin). Use the revision for the reviewed layer from `show`. A scope or file change invalidates the revision; review again before saving. `local` means the active directory manual shown by `show`, which may be in an ancestor. To start a narrower scope, run `collab-init` in that directory instead.
