---
name: collab-init
argument-hint: "[--global]"
description: Interview the user and propose a first personal collaboration manual. Use when the user asks to initialize, create, or set up their collaboration manual for the current directory or explicitly for all projects.
---

# Initialize a collaboration manual

1. Run `hv collab show --details` in the directory where the user invoked initialization. Use `here` as the default write target, even if `local.path` is an inherited manual in a parent directory. Use `global.path` only if the user chose all projects (or passed `--global`). Show the target and scope. If the target already exists, do not overwrite it; use `collab-maintain` instead.
2. Ask only what is needed in addition to existing rules. Use concrete scenarios, such as whether to recommend first or establish background, how to disagree, what the user already understands in this area, or what decisions need alignment. Avoid collecting a biography, credentials, or full conversation transcripts. A directory manual should store differences, not repeat the global manual. If a nearer manual will supersede an ancestor manual, explain that the new file inherits the global manual, not the ancestor's rules.
3. Present a short analysis separating explicit answers from inferences and show the proposed Markdown. Use stable `## lower-case.rule-id` headings, one actionable idea per heading. Same IDs replace whole rules; new IDs add rules. Only write the proposed contents after the user confirms them and the target scope.
4. Supply the approved Markdown via `hv collab init --file -` on standard input (or a private draft with `--file FILE`). Add `--global` only when the user selected global. Do not change directories between preview and write. If the file now exists, stop rather than overwriting it. Reload with `hv collab show` and state the path and what now takes effect. Never generate or install a project `SKILL.md` as part of initialization.
