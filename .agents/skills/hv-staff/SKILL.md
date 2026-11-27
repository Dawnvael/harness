---
name: hv-staff
description: Choose a playbook and staff its steps with suitable personas. Create team.toml for hv expand. Used by the owner before each expansion.
---

# Staff a playbook

Roles (`owner`, `planner`, `checker`, `worker`) determine what an agent can do. Personas specialize a role through guidance, extra principles, a model, or additional tool restrictions.

1. **Read the requirement.** Read the brief's requirement and data statements and the node description. Identify the main risks: sequencing, data meaning, performance, concurrency, or the cause of a defect.
2. **Choose a playbook.** Follow hv-owner's playbook guidance. If none fits, write a Formula in your agent home.
3. **List personas.** `hv personas --need <epic>` lists Epic-specific, project (`<project>/.harness/personas/`), and global personas. The closest layer wins on a name collision.
4. **Match a persona to each step that needs one.** Leave ordinary steps on role defaults.

   | Risk | Persona options | Step |
   |---|---|---|
   | Data meaning or source of truth | `data-steward` (planner), `schema-checker` (checker) | Claim and check |
   | Business sequencing | `sequence-analyst` (planner) | Claim or design |
   | Migration, dual writes, or reconciliation | `migration-worker` (worker) | Implementation |
   | Bug or regression | `test-first-worker` (worker) | Reproduction and fix |
   | Performance | `perf-analyst` (planner) | Investigation |
   | Merging multiple units | `integrator` (owner) | Owner child in a run |
   | Post-implementation diff | `diff-reviewer` (checker) | The default slice review |

5. **Define an Epic persona when needed.** Put it in `<epic-home>/team/personas/<name>.toml`:

   ```toml
   kind = "checker"                     # Must match the step role.
   description = "One sentence about the specialty"
   principles = ["fix-root-causes"]     # Extra, existing principle names.
   prompt = """
   Explain what to check, in which order, and when to report conflict.
   """

   [launch]                              # Optional; can only tighten permissions.
   model = "opus"
   permission_mode = "acceptEdits"
   extra_disallowed_tools = ["Bash(curl *)"]
   ```

   `hv` rejects role changes, `writes` or `disallowed_tools` overrides, looser permissions, unknown principles, and empty prompts.
6. **Write `team.toml` and expand.** In your agent home:

   ```toml
   # Explain the staffing choice in one or two sentences.
   [personas]
   claim = "data-steward"
   check = "schema-checker"
   ```

   Run `hv expand <node> --playbook <playbook> --size <size> --reason "<playbook and staffing rationale>" --team <agent-home>/team.toml`. `hv` records the staffing choice in the node notes.

## Evolve

- **Within an Epic:** If the first unit reveals a gap, add a specialist using `hv add <node> --role ... --persona ...`. Use `--review <sibling>` to review a sibling's change.
- **Across Epics:** At delivery, run `hv retro <epic>` and read `retro.md` for rejection reasons, frame decisions, and principle references. Put proposed personas or playbooks in `<epic-home>/proposals/` with a rationale. Only the agent in the user's current conversation can promote them with `hv promote`, after the user approves.
