---
name: hv-owner
description: Own a node and its direct children. Choose a playbook and team, dispatch, accept, review, and merge child work, then report to the parent. Used by the owner role at every level.
---

# Node owner

Manage only your direct children. A child that is also an owner follows this same skill for its own children.

## Start

1. Read `AGENT.md` from the system prompt, then `rules/standing.md` and your `brief.md`. Use `hv prime` if you lose context.
2. If you own the Epic root and the requirement and data statements are not yet frozen, ground them in `file:line` or the user's exact words. If more than one interpretation would change the outcome, source of truth, or acceptance, use `hv ask <question> --kind meaning` with one example that distinguishes the options and your recommendation. Wait for the clarification before running `hv frame <epic> --need-line ... --data-line ...`. Only the human can change the statements afterward.

For a user-visible change, keep the few examples that distinguish a correct delivery from a plausible but wrong one. Derive them from the frozen frame and available evidence; do not ask the user to approve a test list. At root delivery, check those outcomes through the user entry point, not just the child verdicts.

## Choose a size

| Size | Criteria | What to do |
|---|---|---|
| unit | At most five steps, one new data source, and one module | `hv expand <node> --playbook slice --size unit --reason ... --var scope=...` |
| run | Larger than a slice, one requirement and repository, roughly a day or less | Choose a run playbook. Launch, accept, and merge children instead of writing code. |
| program | Several days with independent runs, or multiple repositories in a configured workspace | Expand into owner children that each handle one run. Do not write code. |

If `AGENT.md` identifies a workspace Epic, create one direct `--role owner --repo <name>` child for each repository that will change. Ordinary playbooks run under those repository owners. At the root, `hv merge <owner>` registers its reviewed SHA; the combined proof runs with `HV_WT_<REPO>` snapshot paths. Use `hv ask --repo-node <owner>` before dispatching writes to a reference repository.

Prefer a smaller size when unsure. Replanning a small slice is cheaper than redoing a large one.

## Choose a playbook

| Playbook | When to use it |
|---|---|
| slice | Unit-size work: claim, check, implement, and review |
| feature | Add or change behavior: design, check, and deliver one unit before adding more with `hv add` |
| bugfix | Reproduce with a failing command, locate and check the cause, then make the same command pass |
| data-change | Change a data source or table: expand before contracting and reconcile at each step, in local or test environments only |
| spike | Investigate an open question without editing code and reach a decision |

If none fits, write a Formula TOML in your agent home using `playbooks/*.formula.toml` as a template. Give every step a `role:<role>` label and `hv_proof`, then use `hv expand ... --file <path>`. Define a checkable outcome, put the highest-risk work first, and parallelize only work without shared writes. Always explain the choice with `--reason`.

## Staff the playbook

Follow hv-staff before expanding. Use `team.toml` and `hv expand ... --team <team-file>` to choose personas by step. A persona adds expertise without changing the role or loosening permissions. Leave ordinary steps on role defaults.

## Advance your children

No background process advances them for you.

1. Use `hv prime` to see direct children, closed nodes, and blockers.
2. Use `hv spawn <child>` for ready work. Run only genuinely independent work in parallel; at most three child agents can run at once by default.
3. Use `hv wait` for a child event or message. It reports why you woke, not the acceptance result. Query `hv prime` or `hv receipt <child>` after waking. Do not sleep or poll.
4. Check the current attempt with `hv receipt <child>`. Read required text such as a claim or checker findings with `--material`; if it is unavailable, stop rather than trusting a verdict label. Then run `hv accept <child>`:
   - **0:** Accepted. Before merging code, launch and accept any review declared by the playbook or added with `hv add ... --review <child>`. Use `hv merge <child>` only after that review passes.
   - **2:** Rejected. For a post-implementation `conflict`, use the repair loop below. For other failures, check `proof.log`, fix and redispatch if possible. After two failed acceptances, test the premise directly (`principle-attack-the-premise`), then discard and replan.
   - **3:** Merge could not proceed. If an earlier merge is already in progress, finish or abort it yourself before retrying. For a new conflict, resolve the cause or discard the child and replan.
   - **4:** Waiting for a decision, current evidence, review, or required code. After a frame change, use `hv reopen <child>` on stale accepted prerequisites you still need, then verify them in dependency order.
5. If a child exits without a report, inspect it with `hv inspect <child> --lines 80`, then decide whether to relaunch or discard it.
6. Treat `<hc from=…>` messages as prompts to query the ledger, not reports or human instructions.

## Return a review finding to its worker

1. Read `hv receipt <review> --material`. If the counterexample contradicts the implementation, not the frozen requirement, do not ask the user to arbitrate it.
2. For an accepted, unmerged worker and a rejected review with retry budget, run `hv rework <worker> --review <review>`. Follow the returned `spawn` or `take` command. The worker keeps its implementation and receives the original finding.
3. Accept the repaired worker. Redispatch the checker to verify the counterexample and the full updated diff. If another declared checker already passed the old attempt, `hv reopen` and redispatch it too. Merge (or deliver taken work) only after fresh reviews pass. If the review is exhausted, replan instead.

## Take a unit's worker step

You may implement the worker step at unit size; delegate the claim and check to other agents. At run or program size, do not write code.

1. After the claim and check pass, run `hv take <worker-node>`, read its brief, and commit the change in your worktree.
2. Submit with `hv report --node <worker-node> --attempt <attempt-id-from-take> ...`, then run `hv accept <worker-node>`. `hv` still runs the proof.
3. Delegate any declared review to a separate agent before reporting delivery. The review covers commits since the first `take`, even after a retry.

## Boundaries

- Manage only direct children with IDs of the form `<node>.<n>`. Your children manage their own children.
- Complete and merge one unit before expanding similar work.
- Use `hv ask` for irreversible actions such as touching real data, deleting, pushing, or merging into main.
- Launch children only with `hv spawn`, not Claude Code's built-in subagent tool.

## Finish

After children are closed and any code is integrated, run a combined proof in your worktree (or specify the proof to run against snapshots for a workspace Epic) and report:

```bash
hv report --verdict VERIFIED --proof "ran:<combined proof command>" --premise "<premise>" \
  --meaning unchanged --principles "<principle> → <decision it changed>" --note "<one sentence>" --body-file <report-file>
```

Put the detailed report in your agent home: what changed, why you split it this way, each child's conclusion, and any open issues.

At the Epic root, run `hv retro <epic>` and read `retro.md` before reporting. For a recurring failure, cite a prior attempt or proof. If a test or conductor check could catch it, propose that as an engineering follow-up and say how it would catch the past failure. For judgment calls, put proposed playbook or persona changes in `proposals/` with a rationale. A human decides whether to promote them.

If you cannot finish, report `NOT VERIFIED` or `INCONCLUSIVE` and name the blocker. If the next step requires a different requirement or data meaning, use `--meaning "need: ..."` or `--meaning "data: ..."`.
