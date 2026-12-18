---
name: create-adr
description: Creates an Architectural Decision Record (ADR) in MADR format, researching the codebase and prior ADRs to fill in real context, alternatives, and consequences, or refines a proposed ADR by interviewing its decider about its weak points and writing the answers back. Use when the user asks to record, log, write, capture, or document an architectural decision, design choice, technology selection, trade-off, or ADR — including phrases like "make an ADR", "write this up as a decision", or "capture why we picked X". Also use to sharpen a proposed ADR before approval — "refine this ADR", "grill me on ADR 7", "what's weak in this decision record", "tighten this up before approval". Also invoke proactively when the conversation is settling a non-trivial architectural question (framework, data model, protocol trade-off, migration sequencing) and no ADR exists yet — offer to record it. Not for accepting an ADR (approve-adr) or changing an accepted one.
argument-hint: The decision to record, or a proposed ADR to refine — path or number
---

# Create ADR

Two modes, one output: a `proposed` ADR.

- **Create** — the request describes a decision. Write a new ADR for it.
- **Refine** — the request names an existing ADR, or asks to refine, grill or tighten one.
  Interview the decider about its weak points and write the answers back.

If the request states no decision and names no ADR, ask what was chosen and over what. Do
not proceed without at least a decision statement.

## What an ADR is here

ADRs are **standalone, append-only policy**. The primary reader is another agent, weeks
or months from now, deciding whether a change respects the decision and whether a driver
has shifted enough to revisit it. State drivers precisely enough to answer "does this
still hold?", and name the rejected options so they are not re-proposed.

**One decision per ADR.** An ADR answers one question, summed up in one sentence — *in
the context of X, facing Y, we chose Z over W, to get V, accepting U*. If yours cannot be,
it holds more than one decision. Keep it to a page or two. Two things make ADRs grow
past that:

- **A second decision.** If a part of the outcome could be reversed on its own while the
  rest still stands, it is a decision of its own and gets its own ADR. Bundled, it can
  only be replaced by superseding everything around it.
- **Design detail.** Interfaces, file layouts, command exit codes, sequences, error
  handling and test plans say *how* to build what the ADR decided. They belong in the spec
  that cites the ADR. Written into an accepted ADR, each becomes binding policy that
  `review-policy` holds code to and that only a new ADR can change.

The ADR keeps the invariants: the few rules a reviewer could cite against a diff to say
that a change breaks the decision.

**Links.** Link to other ADRs via `supersedes`, `superseded-by`, `amends`, `amended-by`
and `related`, and to research via `research` (ids such as `RES-0004`, not paths). Never
write spec, plan or task paths into an ADR: specs cite the ADRs that constrain them, never
the reverse, because specs are renamed and archived.

**Say each thing once.** A rule stated in the Decision Outcome, again as an invariant and
again in a consequence will be edited in one place and not the others. Put each rule where
it belongs. The reasons an option lost go in the Decision Outcome; a project whose earlier
ADRs keep a per-option Pros and Cons section may keep it as house style.

**This skill stops at `proposed`.** A proposed ADR is not policy: `review-policy` ignores
it and nothing else is edited on its account. Acceptance is a separate act by a person,
through `approve-adr`, which applies the back-links, updates the index and registers the
ADR. Never move `status` or `date`, and edit no file but the ADR.

The format is held by `adr.py` in this skill's `scripts/` directory. `check` validates an
ADR against the template, and `approve-adr` gates on it. Resolve it once:

```bash
ADR="<this skill's directory>/scripts/adr.py"
```

## Create

### 1. Find the ADR directory

Use the first that exists: `docs/adr/`, `docs/decisions/`, `docs/adrs/`. If none does, ask
where ADRs should live, defaulting to `docs/adr/`.

### 2. Read the existing ADRs and research

- **Already decided** — if an ADR covers the same choice at the same scope, stop and name
  it. If the intent is to *change* it, that is a supersede or amend, not a duplicate.
- **Supersede or amend** — record the relationship in the new ADR only; the old one stays
  `accepted` and binding until the new one is accepted, when `approve-adr` applies the
  back-link.
  - Replaces the old decision whole → `supersedes:`.
  - Replaces only part of an older ADR, usually one that bundled several decisions →
    `amends:`, and quote the replaced lines in Decision Outcome.
  - Never supersede a whole ADR to change one part and then adopt the rest back by
    reference. That leaves binding policy inside a superseded record. Amend instead.
- **Related** — ADRs this one depends on or complements go in `related:`.
- **House style** — deciders convention, tag vocabulary, project-specific sections.

Then read the research in `docs/research/` or `research/` that bears on the question. Cite
only documents at `status: complete`; follow a `superseded` one's `superseded-by`. A driver
resting on a `Low` finding is an assumption, so write it as one. If a `Revisit When`
condition has been met, say so and suggest `create-research` to refresh it. No research is
fine for a well-understood question (`research: []`); if the choice hinges on facts nobody
has established, say so and offer `create-research` rather than inventing the evidence.

Then read `docs/principles.md` if it exists. Its ranking settles a conflict between drivers. A
driver that defends against one of its accepted risks or serves one of its non-goals does not
count: leave it out, and add no option or invariant for it. If the outcome goes against a
principle, name the principle in the Decision Outcome and say why. The principles weigh
drivers; they do not override an accepted ADR, which binds until a new ADR amends or supersedes
it.

### 3. Scope it to one decision

Write the one-sentence summary before anything else. It is the test of scope, and it
becomes the first line of the Decision Outcome.

If the request settles several things, sort each into:

- **The decision** — the one choice this ADR records.
- **Another decision** — something that could be reversed while the first one stands. Tell
  the user it deserves its own ADR and ask which to record now. Do not fold it in to save
  a step.
- **Design detail** — leave it out, and say in your report that it belongs in the spec.

Ask only when the split is not obvious from the request.

### 4. Scaffold

The slug is kebab-case, verb-first, and names the choice, not the problem. The scaffold
script needs `bash` and `jq`; report either missing before creating anything.

```bash
INIT_ADR="<this skill's directory>/scripts/init-adr.sh"
bash "$INIT_ADR" <slug> <adr-dir> "<title>"
```

It auto-numbers the ADR and prints JSON with `ADR_FILE`, `ADR_DIR`, `ADR_ID` and
`ADR_NUMBER`. Edit `ADR_FILE`.

### 5. Fill it in

Ground it in the code the decision governs, then replace every placeholder; the
template's own text says what each section holds. What it does not say:

- `status` stays `proposed`, even if the user says the decision is already made.
- `deciders` come from the user, never a guess. Ask if you do not have them; `check`
  rejects an empty list.
- Leave `superseded-by` and `amended-by` empty.
- Decision Drivers are specific to this project — a number, a named constraint, a path.
  If the request and the code do not give you enough for the drivers or consequences, ask;
  do not invent numbers.
- Where a driver or consequence rests on a specific finding, name it (`RES-0004 F2`), and
  link each cited research document in References.

### 6. Check

```bash
uv run --no-project "$ADR" check <ADR_FILE>
```

Fix what it reports before showing the ADR to anyone. A `warning:` that the body is long
does not fail the check, but it means step 3 let a second decision or design detail
through: move it out.

### 7. Present it

Show the ADR and flag:

- assumptions you made for lack of information;
- any `supersedes` or `amends`, and that the older ADR stays binding until this one is
  accepted;
- what you left out under step 3: other decisions for their own ADRs, design detail for
  the spec;
- the research cited, and any driver resting on a `Low` finding or a `draft`.

Say it is `proposed`, that this skill can refine it with a short interview, and that
`approve-adr` reviews and accepts it. Run neither unprompted.

## Refine

Find the places a proposed ADR leaves a future reader guessing, ask the decider to settle
them, and write the answers back. This is the last cheap chance to fix the record before
it becomes append-only policy. It makes the record better; it does not judge whether the
decision is right.

### 1. Find the ADR and gate on it

Take the path or number given. Given neither, read the status of each ADR in the ADR
directory and consider only `proposed` ones: one → use it and name it; several → list
them and ask which; none → say there is no proposed ADR to refine and stop. Never offer an
accepted one instead.

```bash
uv run --no-project "$ADR" status docs/adr/NNNN-slug.md
uv run --no-project "$ADR" check docs/adr/NNNN-slug.md
```

Stop and say so if it is not `proposed` — an accepted ADR changes only through a new ADR
that supersedes or amends it — or if `check` fails, in which case fix the failures as in
Create step 6 before interviewing anyone about a half-filled file.

### 2. Find what is weak

Read the whole ADR, the accepted ADRs in the same area (cited or not), the research it
cites, `docs/principles.md` if it exists, and the code it governs. A question the
repository answers is not a question: if the ADR contradicts the code, an ADR or a finding,
put that to the user as a finding.

Look for what would change how a future reader judges a change: a decision a diff cannot
be checked against, platitude drivers, strawman options, an outcome that does not say
which drivers tipped it, consequences with no real cost, invariants no reviewer could
cite, unclear scope, a conflict with an accepted ADR or a wrong `supersedes`/`amends`, a
driver the principles discount or an outcome against a principle that does not name it,
evidence resting on `Low`-confidence or unconfirmed research, and no condition for
revisiting. Wording, section order and formatting are not worth the decider's attention.

**Size comes first.** If the ADR holds a second decision or design detail, ask that before
anything else, as a choice the user can accept in one word: "Should the transport choice
move to its own ADR, and the file layout to the spec?" Do not ask about gaps inside
material that answer would remove.

If nothing worth asking survives, say so and stop.

### 3. Ask

Each question is answerable on its own line, says in a sentence what a future reader would
get wrong if it stays open, and leads with a recommended answer worded so that "yes"
accepts it, followed by a few options or a short free-form answer. Ask a question that
depends on another's answer only once that answer is in.

A user who answers "your call" has delegated the choice, not made it. Use your
recommendation, and write it in as a stated assumption where a reader would otherwise take
it for settled fact.

**The decision itself is not yours to open.** If you think the wrong option won, say so as
your own view and ask whether to change it. Never move the outcome as a side effect of a
smaller answer.

### 4. Write the answers back

| The answer settles… | Write it into… |
|---|---|
| What the decision covers | Context or Decision Outcome, in a sentence a reader cannot miss |
| A vague driver | Replace it with the number, constraint or path; reword whatever leaned on the old wording |
| Why an option lost, or a missing option | Decision Outcome, tied to the driver it failed; a missing option also goes in Considered Options |
| A second decision bundled in | Remove it — outcome, consequences, invariants and all — and list it in your report as an ADR to write. Do not write it yourself |
| Design detail stated as policy | Remove it, keeping only an invariant the decision needs, and list it in your report as belonging in the spec |
| Part of an older ADR this one replaces | `amends`, quoting the replaced lines; `supersedes` only if the whole decision is replaced |
| A cost, risk or rule for future code | Consequences (with how it would be noticed), or Implementation Notes (phrased so a diff can be checked against it) |

- **Settle by removing where you can.** Narrowing or deleting the claim that opened a gap
  beats adding a sentence, carve-out or invariant to qualify it.
- **If a rule or the chosen option changes, change every place that rests on it**, so the
  ADR never states both the old and the new.
- Add no sections and no spec paths. Leave `status`, `date` and `deciders` as they are.

Run `check` after every write and never leave the ADR failing it.

### 5. Report

Give the path, each question with the answer settled on, the sections touched, anything
recorded as an assumption, **Moved out** (decisions for their own ADRs, design detail for
the spec) and **Deferred** (weaknesses not taken up, with why each matters), plus anything
the answers contradicted. Say the ADR is still `proposed` and that `approve-adr` is the
next step if they want it accepted. Then stop.
