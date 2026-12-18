---
name: approve-spec
description: Review a drafted feature spec in a fresh subagent on its substance — is it worth doing now, is the scope honest, are the stories real, could a stranger falsify the done-when list, does it contradict a recorded decision — then either move it to Accepted or send it back with blocking objections. Use only when the user explicitly asks to approve, accept or sign off a spec — "approve this spec", "accept spec 009", "sign this off", "can we build from this". Accepting changes the spec's status, so do not use it to answer "is this spec any good", to critique a draft, or to sharpen one (that is draft-spec on a Draft spec). Reviews specs, not code.
argument-hint: The spec to approve — path or number
---

# approve-spec

Decide whether the work a spec describes should start. Approving moves the spec
from `Draft` to `Accepted`, a claim that the feature is worth building as written.
You can make that claim only because a person asked for it, so you must be able to
say no, and you never run as an automatic step after drafting. A request for an
opinion ("is this any good?") is not a request to approve: answer it without this
skill, or offer draft-spec to revise the spec, and ask whether they want it
accepted.

The calling agent validates and records; a fresh subagent reviews the substance
without the conversation that wrote the spec.

## The script

`scripts/lightspec.py` beside this file owns the format. Resolve it against this
skill's own directory:

```bash
LIGHTSPEC="<this skill's directory>/scripts/lightspec.py"
```

## 1. Find the spec and gate on it — calling agent

Take the path or number you were given. With neither, read the status of each spec
under `specs/` and consider only `Draft` ones: one → use it and name it; several →
list them and ask which; none → say so and stop, without offering an `Accepted`
one. Resolve the target to an absolute path.

```bash
uv run --no-project "$LIGHTSPEC" check specs/NNN-slug/spec.md
uv run --no-project "$LIGHTSPEC" status specs/NNN-slug/spec.md
```

If `check` does not print `ok`, report its failures and stop. If the status is not
`Draft`, report it and stop.

## 2. Delegate the review — calling agent

Start one read-only reviewer in a fresh context with no inherited conversation.
Give it only the absolute spec path, the repository root, and this skill's path,
with instructions to perform steps 3–4 and return their output. It must not
delegate again or run the calling agent's steps.

Do not pass the drafting conversation, a summary of it, suggested concerns, or an
expected verdict. Spawning a subagent alone does not establish isolation: use the
harness's controls to disable conversation inheritance, and if the harness cannot
provide a fresh context, stop and report that an isolated review is required rather
than reviewing in the calling session. Keep a copy of the spec's exact contents at
dispatch. The reviewer reads and searches only: it does not edit the spec, change
its status, or execute project code.

## 3. Review — reviewer

Read the whole spec, then what it should be judged against: the accepted ADRs
bearing on the feature (`docs/adr`, `docs/decisions` or `docs/adrs`), including any
the spec did not cite; `docs/principles.md` if it exists; the research it cites, and
any it should have; and enough of the code it names to tell whether the work items
are plausible.

| Section | The question | A real finding looks like |
|---|---|---|
| Description | Is this worth doing **now**? | The stated reason is decoration, or the problem is asserted rather than evidenced. |
| Prior Decisions | Does it contradict an accepted decision, or quietly make one nobody recorded? | An ADR that constrains this and went uncited; a choice whose consequences outlive this feature, made in passing. |
| Principles | Does it spend work on what the principles accept or rule out, or go against a priority without saying so? | A story or work item that only defends against an accepted risk or serves a non-goal; a trade-off settled against the ranking with no Assumption saying why. |
| Research | Does a story rest on a claim the cited research does not support, or rates `Low`? | A cited finding that says less than the spec assumes; a `draft` or `superseded` document; a factual premise no research backs. `- None` is fine unless the spec turns on a fact nobody established. |
| Out of Scope | Is the boundary defensible, or drawn to make the spec easy? | Something excluded that the feature does not work without. |
| Assumptions | Which assumption, if wrong, invalidates the spec — and is it written down? | The load-bearing guess is missing while harmless ones are listed. |
| User Stories | Does each story describe a user outcome that the work items cover? | A story whose "and" hides a second feature, or a promised behaviour with no owning work item. |
| Work Items | Can each be verified and reviewed without its siblings, with a goal and observable acceptance criteria? Does each deliverable have one owner? | Shared work filed twice, an unowned migration or documentation change, a dependency that only expresses preferred ordering, or an item split so fine that it cannot be checked until a sibling lands. |
| Done When | Do the feature-level criteria verify the assembled feature? | An item only its author could evaluate, or one implying work no item owns. |

A finding you would not hold up the work for is not a finding: wording, ordering
and "consider adding" notes do not change what gets built, and an assumption the
spec already discloses is the system working. Quote the line you object to.

## 4. Verdict — reviewer

Exactly one of:

- **Approve** — build from it.
- **Approve, assumptions on record** — worth building; name the assumptions the
  author is taking on.
- **Send back** — specific objections that change what gets built. Say what must
  change, not how to word it.
- **Needs an ADR first** — the spec quietly decides something whose consequences
  outlive it. Name the decision; create-adr (decisions plugin) records it.

Return the verdict, the findings quoting their lines, any assumptions on record,
and what you checked against: the ADRs, research and code read. If you could not
complete the review, say so rather than choosing an approving verdict.

## 5. Record and report — calling agent

Wait for the reviewer. A failed or incomplete review is not an approval; do not
substitute your own judgment or repair the spec to make it pass.

For the two approving verdicts only, first confirm the spec's contents match what
you dispatched and its status is still `Draft` — a verdict on one revision does not
approve another — then:

```bash
uv run --no-project "$LIGHTSPEC" status specs/NNN-slug/spec.md Accepted
```

The script refuses a spec that fails `check`; if it refuses, believe it.

Lead the report with the verdict, then the findings ordered by how much they change
what gets built, then what the reviewer checked against, so the user can judge
whether its grounding was thin. Say whether the status moved.

## After a rejection — calling agent

Revise only if the user asks for fixes, as a separate authoring step, and cut
before adding: settle each objection by narrowing or removing what it quotes, or by
moving material to its own spec or ADR. Stop for the user before revising if a
blocker needs a scope change, a new ADR or feasibility evidence.

When the user asks to retry, run the review again from step 1 with a fresh
reviewer, keeping the earlier findings in the calling context, and report which
objections were resolved, which recur and which are new. When most of the blocking
objections are new rather than recurring, the spec is too large to converge — each
review samples a different part of it — so say so and recommend cutting or
splitting it before another round. Leave the spec at `Draft` between rounds.
