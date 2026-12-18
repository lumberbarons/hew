---
name: create-principles
description: Writes or amends the project's principles file, docs/principles.md — its ranked priorities, trust model, accepted risks and non-goals — which ADRs, specs and reviews weigh their drivers against, then reports the accepted ADRs the principles argue against. Use when the user asks to write, set up, change or amend the project's principles, priorities, trust model, risk appetite, non-goals or "constitution", or says things like "stop relitigating this in every ADR", "we accept that risk project-wide", "security isn't our top priority here", "write down what we care about". Also offer it, without running it, when the user has overridden the same kind of driver in more than one ADR or spec. Not for recording one decision (create-adr) or coding conventions (agent instructions).
argument-hint: What to change, or nothing to write the principles from scratch
---

# Create principles

`docs/principles.md` ranks what the project cares about and says what it will not spend effort
on. ADRs and specs decide one thing each, so without it every decision argues the same
trade-offs again, and the model's defaults win the argument: maximal security, compatibility,
durability and proof. The principles set the weights; ADRs still make the choices.

The file is the user's. Write only what they confirm, never move a principle as a side effect,
and edit no other file except to add the pointer to the agent instructions. Without the file, the
other skills behave as they always have.

## What belongs in it

A principle earns its place when it settles trade-offs across many decisions **and** the
model would get it wrong by default. Each line says what it outranks or gives up; a line every
project would agree with ("secure, simple, well-tested") settles nothing, so cut it.

- **Priorities, in order.** The ranking is the point: it is what settles a conflict between
  drivers.
- **Trust model.** Who is an adversary, and whether checks guard against mistakes or malice.
  This decides what a review may call attacker-controlled input.
- **Accepted risks.** What the project knowingly carries, each with why.
- **Non-goals.** What it will not build or defend against.

Keep out what lives elsewhere: individual decisions (ADRs — a principle naming a technology is
usually one), coding conventions and procedures (agent instructions), and anything with no cost.
It should fit on a page or two.

`assets/principles-template.md` beside this file is the shape. Keep its opening paragraph and
its "Using this file" section, which tell an agent that reads the file without this skill how
to apply it.

## Create

If `docs/principles.md` exists, this is an amendment.

**Mine before asking.** Read the accepted ADRs, the research they cite, specs' Assumptions and
Out of Scope, and the agent instructions. Look for what the user has already decided more than
once: a risk accepted in a driver or consequence, a cautious or general option rejected, a
"the maintainer accepts…" line, a stance restated in several ADRs. Also look for the opposite:
machinery that several ADRs keep adding, which may be a priority or may be a non-goal nobody
wrote down. Group what you find by theme and draft from it. A project with no ADRs starts from
the user's account of what it is for.

**Interview.** Put the ranking first, then the trust model, then accepted risks and non-goals.
Each question carries your recommended answer, the ADRs it came from, and what would change if
the answer were different. Do not write a priority, trust boundary or accepted risk as settled
until the user has confirmed it. "Your call" on a principle means leave it out: a principle the
user has not taken a position on will be applied as if they had.

Write `docs/principles.md`, then do the steps under **Finish**.

## Amend

Make the change the user asked for and touch nothing else. A change to the ranking or the trust
model shifts how the rest of the file reads: show the user any line that now contradicts it and
ask before changing that line too. Then do the steps under **Finish**.

## Finish

**Drift report.** List the accepted and proposed ADRs that the principles, or the amended
lines, argue against. For each, give the ADR, the claim quoted, the principle it conflicts with,
and whether amending or superseding it would fix it. Name the ADRs checked and found consistent.
The report goes to the user, not into a file, and you edit no ADR: an accepted ADR binds until a
new one, written with create-adr, amends or supersedes it.

**Pointer.** Make sure the repository's agent instructions point at the file, in the files each
agent actually loads (the same files approve-adr registers ADRs in). Where none points at it, add
one line; if the repository has no agent-instructions file at all, create a root `AGENTS.md`
holding it. For example: "`docs/principles.md` ranks this project's priorities and states its trust model,
accepted risks and non-goals. Read it before proposing an architectural change, writing a spec
or reviewing for security."

**Report.** The path, what changed, what the user left open, the drift report, and the
instruction files you touched.
