# hew

Agent skills for tracking work in GitHub Issues or a local tracker through the
[hew](https://github.com/lumberbarons/hew) CLI, usable from any coding agent that loads skills
(Claude Code, opencode, codex).

## Overview

- **raise-issues** — turns structured review findings into hew issues, deduplicated against
  what is already tracked so a review can run repeatedly without re-filing the same work.
- **work-issue** — takes a tracked issue from `hew ready` to a draft PR, test-first, with the
  issue's own "Done when" checklist driving the tests.
- **finish-issue** — reviews an existing PR or committed local branch, verifies it against the
  current default branch, squash merges, and confirms the issue is closed.

Together they close the loop: a review files what is wrong, and the next run picks it up and
fixes it.

## Prerequisites

- [`hew`](https://github.com/lumberbarons/hew) on PATH, authenticated via `gh auth login`
- Run from a checkout of the target repository (`--repo owner/name` overrides detection)
- A repository that keeps its issues in a local `.hew` (`hew init --local`) needs no GitHub, no
  remote, and no `gh`; see [Local trackers](#local-trackers)
- `hew init` once per repo, to create the convention labels

## Session hooks

`hew` can inject its primer (conventions, ready work, live state) at session start, so every
agent begins with tracker context without a manual `hew prime`:

```
hew hooks install opencode    # or claude, codex, cursor
hew hooks remove opencode     # undo
```

The installer writes a managed artifact and tags it `@hew-managed` — for opencode that is
`.opencode/plugins/hew-prime.js` (runs `hew prime` once per session and injects the output as
system context). Only the artifact's own header comment is documentation; edit the hook through
`hew hooks`, not by hand.

## Skills

| Skill | Description | Model-Invocable |
|-------|-------------|-----------------|
| `raise-issues` | File review findings as deduplicated GitHub issues | Yes |
| `work-issue` | Take a tracked issue from claimed to draft PR, test-first | Yes |
| `finish-issue` | Land a reviewed, verified PR or local branch and confirm closure | Yes |

Skill names are agent-neutral. Agents that resolve skills by name (opencode, codex) call them
directly; Claude Code prefixes the plugin name (`/hew:work-issue`).

### Usage

```
raise-issues                       # file them
raise-issues --findings out/code.json --dry-run
raise-issues only P1 and P2

work-issue 42                      # a specific issue, or an epic to descend into
work-issue --batch                 # up to 3 issues, then verify them together
work-issue --batch 5               # a higher ceiling; sizing may still stop sooner
work-issue --dry-run

finish-issue 42                    # finish an existing delivery (issue number, not PR)
finish-issue 42 --dry-run          # inspect and show the landing plan
finish-issue 42 --non-interactive --json out/finish.json
```

## Working an issue

`work-issue` follows the workflow hew prescribes rather than inventing one: `hew ready` →
`hew start` → branch → tests → push → `hew pr`.

Checkout and worktree choices follow the user's and repository's conventions. The skill handles
named branches and detached HEAD by inspecting Git state, preserving an existing issue branch
or attaching a new one before pushing. Each PR carries one issue's changes.

Two properties of that workflow do the heavy lifting.

**Work ends at a PR.** `hew pr` composes the PR from tracker state with exactly one `Fixes #n`,
so the merge closes the issue and the change goes through review. `hew close` stays what it is
in hew — a human deciding no work was needed.

**`hew start` is a lock.** It refuses a claimed issue with exit 3, so two agents cannot take the
same issue and the loser simply moves down the queue. That is what makes an unattended run safe
to point at a shared backlog.

### Local trackers

With a local tracker there is no PR, so the workflow ends one step earlier: `hew ready` →
`hew start` → branch from the local default branch → tests → commit. The committed, unpushed
branch is the delivery, doing the job the draft PR does on GitHub. `work-issue` neither merges it
nor closes the issue: whoever merges (a person, `finish-issue`, or an automated caller) closes with
`hew close --completed` afterwards, so the review gate still sits between delivered and done.

The `### Done when` checklist is what makes the test-first part more than ceremony: the
acceptance criteria already exist, written by whoever filed the issue and checked by whoever
reviews the PR. Behavioural items become failing tests before any implementation; structural
ones ("no call site still passes the raw header") become checks run against the diff, because a
unit test asserting the absence of a pattern is theatre.

Epics are trees, not work — given one, the skill descends to the next ready child, works exactly
that, and leaves the epic open for the next run.

## Finishing a delivery

`finish-issue 42` picks up an existing delivery, reviews it (or reads completed review evidence),
handles scoped repairs, and verifies it against the current default branch. On GitHub it waits
for CI, squash merges the verified head, and confirms the PR's closing reference closed the
issue. On a local tracker it squashes into the local default branch and then closes with
`hew close --completed`, recording the commit. The tracker backend, not the presence of a remote,
selects the path. Default branches need not be named `main`.

The local helper keeps a receipt inside git's common directory. If committing succeeds and
closing fails, retrying closes the existing delivery instead of squashing it again. A queued
GitHub merge or a merged commit with unconfirmed closure is reported as pending, never finished.
Required checks that could not run block finishing; they are not treated as passes.

Work-epic already performs review, repair, verification, and merging in its tested driver. It
does not launch another finish-issue agent per issue. A future native `hew finish` is the right
shared operation for exact-head merging and merge/close recovery; review, project-check
discovery, and repair remain skill responsibilities. The current CLI has no `finish` command,
so the standalone skill uses `gh` and its bundled local helper today.

## Working several at once

`--batch` works up to three issues in one run — each on its own branch, each its own PR — and
then merges them onto a throwaway branch and runs the quality gate over the combination.

That last step is the reason the mode exists. Every issue is branched from the default branch and
gated against it alone, so until the batch is assembled no tree has held two of the fixes at once.
Git catches the overlapping case by itself; what it waves through is two changes in different
files whose behaviours disagree — both branches green, both merging cleanly, the default branch
broken once they land. The integration branch is never pushed and never becomes a PR: it is a
check, and a failing one means two issues filed as independent are coupled, which gets filed as
its own issue rather than patched into either PR.

The ceiling is set before anything is claimed, sized from what the tracker already carries — the
paths in `### Where` and the items in `### Done when`, which are what the run actually spends
context on. An unbounded drain has no equivalent, on purpose: context fills silently, and the
first casualty is the combined verification at the end of the run.

## The review key

Every issue this skill files carries a key in its `### Where` section:

```
review-key: <skill>/<pattern>/<scope>
```

The key is the identity of a *finding*, not of a line of code, which is what makes it survive
the two things that change constantly — line numbers and the model's phrasing of a title.

- `skill` — which review produced it (`tests`, `docs`, `code`, `portability`; the retired `o11y` still matches existing keys);
  legacy `skills` reports normalize to `portability` for new plans, and dedup searches both
  prefixes while preserving existing stored keys
- `pattern` — the root-cause slug the review emitted, from the vocabulary each critique skill
  owns in its own `REFERENCE.md`, passed through unchanged
- `scope` — the deepest directory containing every affected file, derived mechanically from the
  file list rather than chosen, so two runs cannot anchor the same finding differently

Severity is deliberately excluded: it moves between runs, and identity must not.

The key is how candidates are found, not what decides a match. Several findings in one package
share a skill, pattern and directory, and a finding about a fix shares the key of the finding
the fix was for. So a hit is treated as already filed only when its stored key line is equal,
its body describes the same finding, and — for a review of an issue's PR — its `review-of:` line
names that same issue. `scripts/dedup_candidates.py` applies the key and `review-of:` checks;
the body comparison stays with the agent.

Dedup then follows hew's own read order — `hew search` first, `hew list --json --bodies --state
all` when exhaustiveness matters, `hew show` only for a specific candidate — across open *and*
closed issues. A closed-as-completed match means the pattern regressed and is filed fresh with
`--discovered-from`; a closed-as-declined match is suppressed for good.

## Running unattended

The implementation and filing skills are built to survive a scheduled loop; `finish-issue`
also reports unfinished CI, merges, and closure explicitly so a caller can resume them.

`raise-issues`:

- `--findings <path>` takes a findings file instead of scraping conversation context
- `--non-interactive` removes every question and reports the outcome instead
- writes go through `hew apply`, which checkpoints each creation, so an interrupted run resumes
  without duplicating what already landed
- the final report distinguishes "found nothing" from "received nothing", so a broken pipeline
  cannot masquerade as a clean codebase

`work-issue`:

- `--non-interactive` removes every question; `--json <path>` writes a machine-readable outcome
- one issue per invocation by default, so each tick costs one reviewable PR rather than ten
- `--batch` raises that to a bounded few, sized before anything is claimed — there is no
  unbounded mode, because the combined verification is what an overlong run loses first
- `hew start`'s exit 3 keeps parallel runs off each other's work without any coordination
- a run that cannot verify its change pushes the branch, opens no PR, and leaves the issue
  claimed — so the next tick moves on instead of retrying a broken change forever
- `status` separates the four ways to finish with zero PRs: `no_ready_work` (drained),
  `not_eligible` (something else holds the queue), `failed`, and `error` — plus
  `integration_failed`, the one failure that leaves sound PRs behind and must not be retried

The whole pipeline runs unattended end to end:

```
review-tests --json out/tests.json --non-interactive   # critique plugin
raise-issues --findings out/tests.json --non-interactive
work-issue --non-interactive --json out/work.json
```
