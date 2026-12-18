---
name: create-research
description: Write up a piece of research — a question investigated, the findings with their confidence and sources, what is still unknown, and when it goes stale — into docs/research/NNNN-slug.md in a fixed format enforced by a checker script. Use whenever something should be investigated and recorded before anything is built or decided — "research X", "look into whether Y", "investigate Z and write it up", "compare these options before we pick", "what do we actually know about…", "do a spike on…", or findings from the conversation that should be kept. This is the step before an ADR or a spec, and the evidence they cite. Not for recording a decision (create-adr) or scoping a feature (draft-spec).
argument-hint: The question to investigate
---

# create-research

Turn a question into one reviewable file: what was asked, how it was looked into,
what was found and how far to trust each finding, what is still unknown, and when
the answer stops being true. A script owns the format so every research document
comes out identical; you supply the investigation and the judgment.

This is the first step of **research → ADR → spec**: research establishes what is true,
an ADR records what was decided given that, and a spec says what to build. A research
document that quietly makes the decision hides the choice from the person who should make
it.

ADRs and specs cite research; research never links a spec. An accepted ADR's id is added
to the research document's `related` by `approve-adr`, so do not guess at consumers when
you write.

## The script

`scripts/research.py` sits beside this file. Resolve it once against this skill's own
directory and reuse it through the steps below:

```bash
RESEARCH="<this skill's directory>/scripts/research.py"
```

It is stdlib only; run it with `uv run --no-project "$RESEARCH" ...`.

## 1. Decide whether this is research

The request should be a question that looking can answer: "does the export lose rows
when the database fails over?", "what are the real differences between A and B for our
workload?". Three things that look like research are not:

- **A decision.** "Should we use Postgres or DynamoDB?" asks for a choice. The research
  is the part underneath it — what each can and cannot do for this project — and the
  choice belongs in an ADR. Write the research as the evidence, and say in your report
  that the choice itself is a `create-adr` job.
- **A feature.** "Figure out what the watchlist should do" is scoping; use `draft-spec`.
- **A topic.** "Research caching" has no answer. Ask what the person needs to find out
  or decide — at most three questions in one round, each with a recommended option
  first — and do not scaffold until the question is narrow enough to be answered. A
  sprawling document answering no question is worse than no document.

Do not ask what the codebase or the conversation can tell you. When the request is
already a concrete question, go straight on.

## 2. See what already exists

Find the research directory: `docs/research/` or `research/` if either exists, otherwise
`docs/research/` is created for you. Read the titles and research questions of what is
there.

- **Same question already answered, and still fresh.** Stop and tell the user which
  document it is. Do not write a duplicate.
- **Same question, but the answer has gone stale** (a `Revisit When` condition has been
  met, or it is old enough to doubt). Write a new document that lists the old one in
  `supersedes`, then edit the old one: `status: superseded`, add the new id to its
  `superseded-by`, and leave the rest of it alone — it records what was known then.
- **Related but different.** Put the old id in `related`. `related` also takes ADR ids
  (`ADR-0007`): list any accepted ADR that already governs the area under investigation,
  since the question may exist because of it.

## 3. Scaffold

```bash
uv run --no-project "$RESEARCH" new "Does the nightly export lose rows on failover?" --findings 3 --sources 4
```

The script numbers the document from the highest existing `NNNN-`, derives the slug
from the title, stamps today's date, refuses to overwrite, and prints the path it wrote.
Title it with the question or the topic, not the answer — you do not know the answer yet.
Keep the printed path; step 6 checks it.

The counts are only starting slots. Add or delete finding and source blocks as the work
demands; the checker needs the numbering contiguous (`F1, F2, F3`; `S1, S2, S3`), not
any particular count.

## 4. Investigate

Work the question with whatever is available: the code and its history, documentation,
the web, an experiment. Record each source with the date you accessed it. The value of
this document is that a reader can tell what was seen from what was assumed:

- A source is something you actually opened or ran. A fact you remember is not a source;
  if it matters, go and find the page, and if you cannot reach one, say so in Method and
  give that finding `Low` confidence. Never write a plausible URL or file path from memory.
- An experiment is a source too. Record what you ran and what it printed, in the finding,
  so it can be repeated.
- If a tool you needed was unavailable (no network, no access to the system under
  question), say that in Method. A reader who knows the web was not searched reads the
  document differently from one who assumes it was.

## 5. Fill it in

Replace every `<FILL: ...>` marker; the marker text is the instruction for that slot.
`reference/example-research.md` is a filled document written to be imitated.

**Confidence is a promise about how far to lean on a finding.** `High` is directly
observed or stated by the authoritative source, and you would expect a rerun to agree.
`Medium` rests on one source, or on observation plus a reasonable inference. `Low` is
inference, a secondary source, or something you could not verify. When a finding mixes
observation and inference, say which part is which in the text — and give it the
confidence of the weaker part. Calling everything `High` makes the scale useless.

**Findings are claims, not topics** — "a failover kills the cursor", not "failover
behaviour". **Conclusions stop at the evidence**: "we could not tell" is an answer, with
the missing piece in Open Questions, and a choice between options is left to an ADR.

## 6. Check

Check the exact path step 3 printed:

```bash
uv run --no-project "$RESEARCH" check docs/research/0003-nightly-export-failover.md
```

Fix what it reports and run it again until it prints `ok`. Never report the document
finished while the check fails.

The checker sees shape, not whether a citation supports its claim or a confidence is
earned; that judgment stays yours.

## 7. Report

Give the path, the number of findings with their confidences, the open questions, and
anything the user should overturn — an assumption about scope, a source you could not
reach. If the question turned out to hide a decision, say so and name `create-adr` as
the next step, which will cite this document by id; if it was feeding a feature,
`draft-spec`, which cites it in the spec's Research section.

The document is left at `status: draft`. Change it to `complete` only when the user
confirms it. Then stop: do not write the ADR or the spec, and do not make the change the
research points at.
