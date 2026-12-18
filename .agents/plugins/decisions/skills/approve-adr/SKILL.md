---
name: approve-adr
description: Review a proposed ADR in a fresh subagent on its substance — is there one real decision with the design left to the spec, are the drivers specific, are the rejected options real, are the consequences honest, could a diff be checked against its invariants, does it contradict an accepted ADR — then either accept it, which makes it binding policy and registers it where agents will read it, or send it back with blocking objections. Use only when the user explicitly asks to approve or accept an ADR, or to make it binding — "approve ADR 7", "accept this ADR", "make this decision policy". Accepting changes the ADR's status and edits the index and agent instructions, so do not use it to answer "is this ADR any good", to critique a draft, or to sharpen one (that is create-adr on a proposed ADR). Reviews ADRs, not code.
argument-hint: The ADR to approve — path or number
---

# approve-adr

Decide whether a proposed ADR should become policy, reading it the way someone would who
has to live under it. The checker already covers shape; this is a judgment about the
decision record.

Acceptance is what makes an ADR bind: `review-policy` holds code to accepted ADRs and
reports a violation as P1, and the registration below is how future agents learn the ADR
exists. So the review must be able to say no, and it must not be the author's: the calling
agent handles validation, status and registration, and a fresh subagent does the substance
review without the conversation that wrote or refined the ADR.

Run this only when the user has asked for the ADR to be approved or accepted. A request for
an opinion — "is this any good", "what do you think of ADR 7" — is not that, because a
verdict here moves the status and edits other files. Answer it without running this skill,
or offer to refine the ADR with `create-adr`, and ask whether they want it accepted.

The format is owned by `adr.py`, with a copy in this skill's `scripts/` directory:

```bash
ADR="<this skill's directory>/scripts/adr.py"
```

## 1. Find the ADR

Take the path or number given. Given neither, read the status of each ADR in the ADR
directory (`docs/adr/`, then `docs/decisions/`, then `docs/adrs/`) and consider only
`proposed` ones: one → use it and name it; several → list them and ask which; none → say
there is no proposed ADR to approve and stop. Never offer an accepted one instead.

Resolve the ADR to an absolute path.

## 2. Gate on shape and readiness

```bash
uv run --no-project "$ADR" check --ready docs/adr/NNNN-slug.md
```

If it does not print `ok`, stop and report the failures. `--ready` adds what acceptance
needs on top of a well-formed file: it is still `proposed`, every ADR it supersedes or
amends is accepted, and every research document it cites is `complete`. A `warning:` that
the body is long does not fail the gate; the reviewer judges size.

## Delegate the review

Start one read-only reviewer in a fresh context with no inherited conversation. Give it
only the absolute ADR path, the repository root, and this skill's path, with instructions
to perform steps 3–5 and return the verdict and findings described in step 5. It must not
delegate again or run steps 1–2 or 6–8.

Do not pass the writing or refinement conversation, a summary of it, suggested concerns,
or an expected verdict. Use the harness's controls to disable conversation inheritance;
spawning a subagent alone does not establish isolation. If the harness cannot provide a
fresh context, stop and report that an isolated review is required rather than reviewing
in the calling session.

Keep the ADR's exact contents at dispatch. The reviewer reads and searches only: it does
not edit the ADR, change its status, or execute project code.

## 3. Ground yourself — reviewer

Read the whole ADR, every accepted ADR in the same area (including ones it does not name),
the research it cites with each finding's confidence and the document's `Revisit When`,
`docs/principles.md` if it exists, and enough of the code it governs to tell whether the
Context is true and whether accepting the ADR would put code that exists today in violation
of it.

## 4. The questions — reviewer

One per section; they are the whole review.

| Section | The question | A real finding looks like |
|---|---|---|
| The whole record | Is this one decision, with how to build it left to the spec? | A part of the outcome that could be reversed while the rest stands; interfaces, file names, exit codes, sequences or test plans stated as policy; the same rule stated in several sections, in words that disagree. |
| Context and Problem Statement | Is there a real decision to make, with forces specific to this project? | A problem asserted rather than evidenced; a choice the code already made, with no forces recorded. |
| Decision Drivers | Could a reader tell when a driver has shifted? | "Must be scalable"; a number nobody can source; a driver that only the chosen option satisfies; a driver defending against a risk the principles accept, or serving one of their non-goals. |
| Considered Options | Would a reasonable engineer propose each rejected option? | A strawman; the alternative the team is actually weighing missing; "do nothing" absent where it is real. |
| Decision Outcome | Do the drivers tip toward the chosen option, and would a changed driver flip it? | An outcome that restates the choice without saying why; a reason that is not among the drivers; an outcome against a principle that does not name it and say why. |
| Consequences | Are the negatives real costs, and does each risk say how it would be noticed? | No negatives at all; a risk with no signal; a cost the Context contradicts. |
| Implementation Notes | Could a diff be checked against each invariant? | "Follow best practice"; an invariant no reviewer could cite a line against; existing code that already violates it, undisclosed. |
| Relationships | Does it contradict, duplicate or quietly narrow an accepted ADR? Are `supersedes` and `amends` right? Does it lean on research that is `Low` confidence, or state a `Low` finding as fact? | An uncited ADR it conflicts with; a `supersedes` that retires more than the new ADR replaces, where `amends` would replace only that part; another ADR adopted "by reference, with exceptions"; an `amends` that does not quote the lines it replaces; a driver resting on a `Low` finding written as settled. |

**A finding you would not hold up the decision for is not a finding**, and a review that
always finds something is one nothing can pass. Quote the line you object to. Do not
object because you would have chosen differently, or over something the ADR's own
Consequences already disclose.

**Hold the decision, not the design.** When the ADR carries a second decision or design
detail, that is the finding, and its fix is to take the material out: the second decision
to its own ADR, the detail to the spec. Lead with it, and do not list further defects
inside the material it moves out; they are for that ADR's review or the spec's. Object to
a defect in design detail on its own only when the decision itself depends on it.

## 5. Reach a verdict — reviewer

Exactly one of three:

- **Approve** — nothing found that changes how a future reader would judge a change.
- **Send back** — specific objections that change what the ADR says, including an
  assumption a future reader needs *in* the ADR, since an accepted ADR cannot be revised.
  Say what must change, not how to word it, and prefer removing or narrowing a claim over
  adding a caveat. A gap in how the decision will be built belongs in the spec, not the
  ADR. For a conflict with an accepted ADR, name it and say whether the fix is to narrow
  this decision, amend that one, or supersede it.
- **Needs research first** — the choice hinges on facts nobody has established. Name the
  question and suggest `create-research`.

Return the verdict, the findings quoting the lines objected to, and what you checked it
against: the ADRs, research and code read. If you could not complete the review, say so
instead of choosing Approve.

## 6. Record it — calling agent

A failed or incomplete review is not an approval. Relay the verdict and objections as
given; do not substitute your own judgment or repair the ADR to make it pass.

Before recording an approval, check that the ADR's contents match what you dispatched and
that it is still `proposed`. If either changed, stop: the verdict does not approve a
different revision.

Only for **Approve**:

```bash
uv run --no-project "$ADR" status docs/adr/NNNN-slug.md accepted
uv run --no-project "$ADR" backlinks docs/adr/NNNN-slug.md
```

`status` refuses on an ADR that fails `check --ready`; if it refuses, believe it. It moves
`status` to `accepted` and `date` to today and changes nothing else. `backlinks` marks each
ADR this one supersedes as `superseded` with this one in its `superseded-by`, names this
one in the `amended-by` of each ADR it amends (which stays `accepted`), and adds this ADR's
id to the `related` of each research document it cites. It is safe to run again.

## 7. Make it discoverable — calling agent

Only after step 6 has succeeded.

**The index.** If the ADR directory has an index (`README.md`, `INDEX.md`), add the ADR in
the existing format and update the status of any ADR `backlinks` marked superseded. With no
index and three or more ADRs, offer to create a `README.md` listing them as
`id | title | status | date`.

**The agent instructions.** Update the repository instruction files each supported agent
actually loads — follow overrides, configured paths and imports, and where several share
one document update that document. Never edit user-global instructions. If the repository
has none, create a root `AGENTS.md`. Report which files you updated.

In each, find the `## Architectural Decisions` section. If it exists, add a row for this
ADR in the existing format; remove the row of any ADR `backlinks` marked superseded; keep
the row of any ADR this one amends and end its description with "Amended by ADR-NNNN" and a
few words on what changed. If it does not exist, append (substituting the real ADR
directory):

```markdown
## Architectural Decisions

ADRs live in `<adr-dir>/`. Read the relevant ADRs before proposing architectural changes — they encode constraints and rejected alternatives. When writing or modifying a spec, cite the ADRs that constrained it in the spec itself; ADRs do not track their downstream consumers. An ADR does name the research it rests on (its `research` frontmatter) — read that before overturning a decision.

| ADR | When this applies |
|---|---|
| `<adr-dir>/<NNNN-slug>.md` | <1-line description of the area/situation this decision governs> |
```

"When this applies" describes the *situation* that should make a future agent read the
ADR, not the title restated. Good: "Any change to event persistence, replay semantics, or
write-path latency in `services/ledger/`". Bad: "When using the event store".

## 8. Report — calling agent

Lead with the verdict. Then the findings, each quoting its line, ordered by how much they
change how the ADR would be read. Then what the reviewer checked it against, so the user can
judge whether its grounding was thin. If you recorded approval, say the status moved and
list the files `backlinks`, the index and the registration touched.

## Follow-up after a rejection — calling agent

Revise only if the user asks for fixes, and revise by cutting first: settle each objection
by removing or narrowing the claim it quotes, or by moving the material to its own ADR or
to the spec, before adding a sentence. Added text is new material the next reviewer has not
seen. After editing, make every place that states a changed rule agree.

Stop for the user's decision before revising if a blocker requires changing the decision,
narrowing or superseding binding policy, or gathering new research.

If they ask to retry, run again from step 1 with a fresh reviewer, keeping the earlier
findings in the calling context. After each blocked round, report which objections were
resolved, which recur and which are new. **When most blocking objections are new rather
than recurring, the ADR is too large to converge** — each review is sampling a different
part of it. Say so plainly and recommend splitting it or cutting it to the decision before
another round, rather than another round of fixes.
