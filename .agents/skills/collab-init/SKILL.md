---
name: collab-init
argument-hint: "[--global]"
description: Interview the user and propose a first personal collaboration manual. Use when the user asks to initialize, create, or set up their collaboration manual for the current directory or explicitly for all projects.
---

# Initialize a collaboration manual

1. Run `hv collab show --details` in the directory where the user invoked initialization. Use `here` as the default write target, even if `local.path` is an inherited manual in a parent directory. Use `global.path` only if the user chose all projects (or passed `--global`). Show the target and scope. If the target already exists, do not overwrite it; use `collab-maintain` instead.
2. Start from a task or correction the user has already described. Ask only what would change the next interaction; use these examples as prompts, not a questionnaire:
   - **Style:** "In a design discussion, should I lead with my recommendation, or explain what needs deciding first? When would you want the reverse?"
   - **Familiarity:** "For this project's refund work, what can I assume you already know, and what project-specific context should I explain before recommending a change?"
   - **Decisions:** "Which choices would you want to make yourself? For example, should I handle reversible local implementation choices but bring you changes to a public interface or business rule?"

   Don't collect a biography, credentials, chat transcripts, or project facts. A directory manual should store differences, not repeat the global manual. If a nearer manual will supersede an ancestor manual, explain that the new file inherits the global manual, not the ancestor's rules.
3. Show the proposed Markdown and distinguish what the user said from what you inferred. Use stable `## lower-case.rule-id` headings, one actionable idea per heading. Name the situation and what the agent should do, with an exception only when it matters. For example, `## context.refunds` could say: "I know the settlement concepts but not this project's refund flow. Skip the basics and explain which events matter to reporting before asking me to choose." Same IDs replace whole rules; new IDs add rules. One useful rule is enough; if nothing is worth saving, don't create a manual. Write only after the user confirms the wording and target scope.
4. Supply the approved Markdown via `hv collab init --file -` on standard input (or a private draft with `--file FILE`). Add `--global` only when the user selected global. Do not change directories between preview and write. If the file now exists, stop rather than overwriting it. Reload with `hv collab show` and state the path and what now takes effect. Never generate or install a project `SKILL.md` as part of initialization.
