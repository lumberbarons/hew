---
name: draft-spec
description: Draft a lightweight feature spec — description, prior decisions, user stories, independently verifiable work items, and feature acceptance criteria — into specs/NNN-slug/spec.md in a fixed format enforced by a checker script, or revise an existing Draft spec by interviewing its author about the rough edges and writing the answers back. Use whenever a feature should be specified before it is built — "spec this out", "write a spec for X", "scope this feature", "plan this feature", "turn this into a task list", or a feature description handed over for planning — and whenever a Draft spec should be sharpened — "refine this spec", "clarify spec 009", "grill me on this spec", "what's unclear in this spec", "tighten this up before approval". Leaves the spec at Draft; approving one is the separate approve-spec skill. Not for a single bug fix, a one-file change, or a spec already Accepted.
argument-hint: Describe the feature to specify, or name a Draft spec to refine
---

# draft-spec

Turn a feature request into one reviewable file: what it is, the decisions it
must respect, prioritised user stories, the work items, and how anyone can tell it
is done. Or, given a spec that is already at `Draft`, find where it leaves a reader
guessing, have its owner settle those points, and write the answers back. A script
owns the format; you supply the judgment.

This skill writes no code, cuts no branches, files no issues, and never moves a
spec off `Draft` — that is `approve-spec`, invoked deliberately by a person.

## The script

`scripts/lightspec.py` sits beside this file, stdlib only. Resolve it against this
skill's own directory, not a hardcoded install path:

```bash
LIGHTSPEC="<this skill's directory>/scripts/lightspec.py"
```

It has three subcommands: `new` writes a skeleton, `check` validates a filled
spec, `status` reads (or, for approve-spec, moves) the status.

## Which mode

- **Draft a new spec** when you were given a feature to specify.
- **Revise a Draft spec** when you were given a spec path or number, or asked to
  refine, clarify or grill one. With no spec named, read the status of each spec
  under `specs/` and consider only `Draft` ones: one → use it and name it; several
  → list them and ask which; none → say so and stop. Do not offer an `Accepted`
  spec instead — editing one quietly voids its review; say so and let the user
  decide whether it should be re-drafted. If `check` fails on the target, finish
  it as a draft first rather than interviewing someone about a half-filled file.

## Rules that hold in both modes

**Prior decisions.** Look for ADRs under `docs/adr`, `docs/decisions` or
`docs/adrs`. Cite only **accepted** ones that constrain this feature, each with its
link and one line on the constraint it places here. `- None` when nothing applies.
If the feature would contradict an accepted decision, say so in the bullet and in
your report. If it forces a decision nobody has recorded, put it in Assumptions
and suggest an ADR (create-adr, decisions plugin). `check` resolves every citation
link, so cite only what you found.

**Principles.** Read `docs/principles.md` if it exists. Its ranking settles a
trade-off between stories or work items. Leave out work that only defends against
one of its accepted risks or serves one of its non-goals. If the spec goes against
a principle, say which and why in Assumptions and in your report.

**Research.** Look under `docs/research` or `research`. Cite a document only if it
is `status: complete` and not superseded (follow `superseded-by`), and cite the
finding the spec leans on — `RES-0004 F2` — not the document. A `draft` document or
a `Low`-confidence finding can be relied on only by saying so in Assumptions. Prefer
an ADR built on the research over the research itself. If a `Revisit When`
condition has been met, or the feature turns on a fact nobody established, say so
in your report and offer create-research.

**Guesses go in Assumptions.** Ask the user only where a wrong guess would change
what gets built or how it is tested, with a recommended answer for each question.
Anything the codebase, an ADR or the research answers is not a question. When the
user answers "your call", use your recommendation and record it in Assumptions, not
as a settled fact.

**Stories** are written from the user's side: `As a <role>, I want <capability> so
that <outcome>`, then the flow, the constraint that shapes it, and the edge case
that matters. **Work items** are the implementation plan, each filed as one issue.
Size them by cohesion, not by a target size: a work item is one deliverable whose Done
when can be checked, and whose diff reviewed, without its siblings. Work that only makes
sense together, such as an interface and its only consumer, is one work item. Each takes:

- `### WI<n> — <title> (P<0-4>)`; P1 is essential to shipping the feature.
- `**Goal**` is the outcome, `**Where**` comma-separated backticked paths,
  `**Approach**` one line or plain bullets, `**Done when**` plain bullets a reviewer
  can verify.
- `**Supports** US1, US2` links the stories it serves; omit it for feature-wide work.
  `**Blocked by** WI1` only for a hard prerequisite. Multiple references are
  comma-separated.
- Every deliverable — migrations, wiring, documentation, test changes — has exactly
  one owning work item, and every story is covered.

US numbers run in order; WI references must resolve.

**Status.** `new` writes `Draft`, and this skill never changes it. The vocabulary is
closed:

| Status | Means |
|---|---|
| `Draft` | Written, not yet agreed. |
| `Accepted` | Agreed; build from it. Set by approve-spec. |
| `Implemented` | Built and merged; kept as the record of intent. |
| `Superseded` | Replaced, with a link: `**Status**: Superseded by [011 Watchlist v2](../011-watchlist-v2/spec.md)`. |

**Check the exact path.** Run `check` on the path `new` printed or the spec you are
revising, and keep going until it prints `ok`:

```bash
uv run --no-project "$LIGHTSPEC" check specs/009-price-drop-watchlist/spec.md
```

Never use `--latest`: it resolves to the highest-numbered directory under `specs/`,
which in a repo that used another spec tool is a spec in a format lightspec knows
nothing about, and "fix what it reports" would then have you rewriting somebody
else's spec. The checker sees shape only; read Done When once more with it green
and ask whether a stranger could fail each line without reading the diff.

## Drafting a new spec

```bash
uv run --no-project "$LIGHTSPEC" new "Price Drop Watchlist" --stories 2
```

`new` auto-numbers from the highest `specs/NNN-`, derives the slug, refuses to
overwrite, and prints the path. Replace every `<FILL: ...>` marker — the marker
text is the instruction for that slot. `reference/example-spec.md` is a filled spec
written to be imitated. Name real files in the work items; adjust the work items to
what one issue can review.

Report the path, the stories and work items, and every assumption the user should
overturn. Say the spec is at `Draft`, that draft-spec can revise it with an
interview, and that approve-spec reviews and accepts it if they want that.

## Revising a Draft spec

Read the whole spec and what it cites. Find the places where two readers would
build or test different things: scope a reader would assume, roles treated as one,
the edge case that matters, vague words carrying weight ("fast", "recent"),
load-bearing guesses, stories no work item covers, work the principles rule out,
Done When items only the author could judge, one thing with two names, a decision
made in passing. Skip wording,
technology and task ordering — those belong to the implementer. If nothing would
change what gets built, say there is nothing worth an interview and stop.

Ask each question as a full sentence the user can answer from that line alone,
with why it matters and a recommended answer first. Stop as soon as the user says
"done" or "enough".

Write each answer where a reader will look for it. The format is closed — `check`
accepts only the standard sections in order — so there is no Clarifications log;
the answer goes into the body, and the history is in git.

| The answer settles… | Write it into… |
|---|---|
| What is or is not included | Out of Scope, or the story's detail paragraph |
| A behaviour or an edge case | The story it belongs to |
| A vague word | The number or rule, wherever the word appears |
| A guess that was listed | The fact where it applies; remove it from Assumptions unless still unconfirmed |
| How to tell it works | A bullet on the owning work item, or Done When for the assembled feature |
| Work that follows from it | The owning work item, or a new one with paths and acceptance criteria |
| A term | One name, everywhere |

Replace contradicted lines rather than adding beside them, and touch only what an
answer settled. An answer that reveals a missing story, or one story that is really
two, goes back to the user — new scope is their call, not a side effect. Run
`check` after every write; never leave the spec failing it.

Report each question with the answer settled on, the sections touched, what was
recorded as an assumption because the user delegated it, what you deferred and why
it matters, and anything an answer contradicted (an accepted ADR, a cited finding).
Say the spec is still at `Draft`.

## Portability

Nothing in the format is tied to a tracker: one work item maps to one issue, its
acceptance criteria carry into the issue body, and P0–P4 matches the usual priority
labels. Filing is the user's next step (spec-to-epic, once the spec is Accepted).
