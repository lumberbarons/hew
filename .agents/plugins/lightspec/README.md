# lightspec

Skills for the lightspec spec pipeline: turn a feature request into one reviewable spec file,
revise it, approve it on substance, and file it as a hew epic. Usable from any coding agent that loads
skills (Claude Code, opencode, codex).

## Overview

The process this serves is **research → ADR → spec → approve → implement**:

- **draft-spec** — turns a feature request into `specs/NNN-slug/spec.md`: description, prior
  decisions, the research it relies on, user stories, prioritised work items, and feature acceptance criteria. A script
  (`lightspec.py`) owns the format so every spec comes out identical; the skill supplies the
  judgment. Given a Draft spec instead, it interviews the author about the rough edges — vague
  terms, missing edge cases, load-bearing guesses, sections that disagree — with a recommended
  answer for each question, and writes the answers back. Specs stay at `Draft`. When the project
  has a `docs/principles.md` (decisions plugin), its ranking settles trade-offs and work that only
  defends an accepted risk or serves a non-goal is left out; approve-spec checks the same.
- **approve-spec** — reviews a Draft spec the way someone who has to live with it would, and
  either moves it to `Accepted` or sends it back with blocking objections. A fresh, read-only
  subagent reviews without the drafting conversation; the calling agent validates the spec
  and records the verdict. One question per section; a finding that would not hold up the
  work is not a finding.
- **spec-to-epic** — files an Accepted spec as a hew epic: one epic issue carrying the spec's
  framing, one child issue per work item, with its own acceptance criteria so `work-issue`
  can drive them test-first. Its bundled checker gates on shape and status even when the
  other skills are not installed.

## Prerequisites

- `python3` (stdlib only — the scripts need no virtualenv) and `uv` for the documented
  `uv run --no-project` invocations
- `spec-to-epic` additionally needs [`hew`](https://github.com/lumberbarons/hew) on PATH,
  authenticated via `gh auth login`
- Run from a checkout of the target repository
- `approve-spec` needs a harness that can start a subagent without inheriting the calling
  conversation. If that isolation is unavailable, it stops without approving.

## Skills

| Skill | Description | Model-Invocable |
|-------|-------------|-----------------|
| `draft-spec` | Draft a feature spec into `specs/NNN-slug/spec.md`, or revise a Draft spec through an interview | Yes |
| `approve-spec` | Review a Draft spec on substance; accept or send back | Yes |
| `spec-to-epic` | File an Accepted spec as a hew epic with child issues | Yes |

Skill names are agent-neutral. Agents that resolve skills by name (opencode, codex) call them
directly; Claude Code prefixes the plugin name (`/lightspec:draft-spec`).

## Usage

```
draft-spec "Price Drop Watchlist"          # produce specs/NNN-slug/spec.md at Draft
draft-spec 009                             # clarify a Draft's rough edges; stays Draft
approve-spec 009                           # substance review; moves to Accepted or sends back
spec-to-epic 009                           # file it in hew as an epic with children

spec-to-epic specs/001-x/spec.md           # by path instead of number
```

## The pipeline

```
research + ADR (decisions plugin) ─→ draft-spec ─→ approve-spec ─→ spec-to-epic ─→ hew epic
                                                     (human gate)     └→ work-issue per child
```

Each skill hands off at a file or tracker boundary and stops: draft-spec never approves, never
files; approve-spec never edits the spec it reviewed; spec-to-epic never starts the work. The
chain is safe to stop at any link, and each link is invocable on its own.

## The format

`lightspec.py` generates the skeleton and checks the result, so the format is enforced rather
than described. Closed vocabularies the checker holds shut:

- **Status** — `Draft | Accepted | Implemented | Superseded`. Nothing else passes; only
  `Superseded` may carry text after the word, and only a link.
- **Work Items** — one per child issue, with its own goal, paths, approach, and acceptance criteria. Link to supported stories and name any hard prerequisites.
- **Priorities** — on work items, P1 is what makes the feature worth shipping at all; P2/P3 what makes it good.
- **Done When** — plain bullets describing observable checks on the assembled feature. Issue closure tracks completion.

Citation links in Prior Decisions and Research are resolved against the repository by `check`, so
a plausible-looking path to an ADR or research document that does not exist is caught rather than
believed. Research is optional for older specs, and new skeletons always carry it (`- None` when
nothing bears on the feature). Specs cite research; research never links to a spec.

## Maintenance

The format is defined twice — skeleton generator and checker — and the tests pin them together:

```bash
scripts/run-tests.sh tests/lightspec/draft-spec tests/lightspec/spec-to-epic
```

A fresh skeleton must fail the check for its `<FILL: ...>` markers and nothing else;
`reference/example-spec.md` must pass.

The checker shipped by approve-spec and spec-to-epic, and the example shipped by
spec-to-epic, are synchronized from draft-spec by `scripts/sync-skill-files.sh` at the
marketplace root. Edit the source and run the sync; CI checks for drift. The spec-to-epic
tests also copy just that skill to an isolated install and exercise validation against a
separate target checkout and worktree.
