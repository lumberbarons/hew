---
name: work-issue
description: Take a hew-tracked GitHub issue from claimed to draft PR (on a local tracker, to a committed branch), test-first — select from `hew ready`, claim it, branch, drive the issue's own "Done when" checklist as tests, verify, push, and open the PR with `hew pr`. Use whenever the user wants a tracked issue worked, fixed, implemented, or delivered — "work the next issue", "fix #42", "implement that bug", "pick up the next ready item", "what's ready — go do it", "fix a few bugs", "drain the backlog". Use it after the raise-issues skill files findings, and inside any scheduled or looping agent that works a hew backlog unattended. Handles bug, task, and enhancement issues; `--batch` works several in one run and verifies them together; given an epic it descends to the next ready child rather than working the epic directly.
argument-hint: "Optional issue number, or flags: --batch [n], --non-interactive, --json <path>, --dry-run"
---

# Work Issue

One issue, from `hew ready` to a draft PR — or, on a local tracker, a committed branch — with the
issue's `### Done when` checklist as the test list.

The `hew prime` primer, injected at session start, carries the workflow, conventions, and command
surface; this skill assumes it. If it is not in context, run `hew prime` first. Use it and
`hew <cmd> --help` to pick commands, and reuse what a command already returned instead of reading
it again. [REFERENCE.md](REFERENCE.md) has the outcome-file schema and the branch and commit
conventions.

Two rules carry the most weight:

- **Closing is not delivering.** The merge closes a delivered issue, through the `Fixes #n` that
  `hew pr` composes. Never `hew close` work you did. On a local tracker the close
  (`hew close <n> --completed`) still follows the merge, and the merge is not this skill's.
- **Never `hew start --force`.** Exit 3 from `start` is the lock that lets this run beside another
  agent; the loser moves down the queue. `--force` is for a human clearing a stuck claim.

## Arguments

Strip flags from the input; what remains is the target.

- **`<n>`** — work issue `n`. If it is an epic, descend to its next ready child.
- **`--batch [n]`** — work up to `n` issues (default 3), then verify them together. Sizing in
  Step 1 can lower `n`, never raise it.
- **`--non-interactive`** — ask nothing. Where this skill would prompt, report the outcome and stop.
- **`--json <path>`** — also write the outcome file in [REFERENCE.md](REFERENCE.md).
- **`--dry-run`** — resolve the target, show the plan, and stop without claiming.
- **anything else** — implementation guidance that applies throughout.

## Prerequisites

`hew` on PATH and authenticated: exit 4 from any `hew` command means `gh auth login`, and
unattended that is an `error` outcome, not an empty queue. A clean working tree before claiming —
otherwise stop and say so; do not stash on the user's behalf.

## Local trackers

A repository can keep its issues in a local `.hew` directory (`hew init --local`). Detect it from
the primer: a local tracker's workflow line ends in `hew close <n> --completed` where GitHub's says
`hew pr`. Do not probe with `hew pr`; its refusal would read as a failed delivery.

- The base is the local default branch: read `origin/<default>` below as `<default>`.
- Nothing is pushed. The committed `<prefix>/<n>-<slug>` branch is the delivery; keep that name,
  since it is how the branch is matched to its issue.
- Do not merge it and do not close the issue. Whoever merges closes; the issue stays claimed until
  then.
- What `--testing` would carry goes in the report and the outcome's `gate`.

## Step 1 — Resolve the target

**No issue number:** take the first eligible entry from `hew ready`. The list is priority-sorted
with ties toward the oldest, so walking down it is the selection rule; do not re-rank by what
looks quick or interesting. `hew ready` never lists epics, and this path never descends into one.
Empty output is `no_ready_work`: report it and stop.

**An issue number:** check whether it is an epic and whether it is open. Closed: say so and stop.
Epic: descend.

**Epic descent** (only when an epic was named): read its children with `--json` — `state`,
`inProgress`, assignees, `openBlockers`, priority. The listing includes closed children and is not
priority-sorted, so filter to `state: "open"`, apply eligibility, sort by priority yourself, and
take the top one. Report the epic's progress, work exactly that one child, and leave the epic open.
If every child is closed, say a human should close the epic. `--batch` does not apply to an epic:
a child's blockers clear on merge, not on push.

**Eligibility.** Skip to the next candidate when:

| Condition | What to do |
|---|---|
| `inProgress` and assigned to someone else | Skip. The claim in Step 2 is still the authority; this listing can be stale. |
| `untriaged` (no priority or no type) | Interactively, ask. Unattended, skip and count it — never invent a priority to get past `start`. |
| Open blockers (explicit number only; `hew ready` excludes these) | Name the blockers and stop. |

Ready work that is all ineligible is `not_eligible` with a reason, never `no_ready_work`.

**Sizing the batch.** Under `--batch`, read the first `n` eligible candidates' bodies before
claiming anything. By default, an issue whose `### Where` names more than three paths or whose
`### Done when` has more than five items is large: work it alone and end the batch there. The run
cannot measure its own remaining context, so size from what the tracker carries. Queue order
decides the batch; do not regroup by area.

Sizing sets how many, not which: each iteration returns to this step and re-reads `hew ready`, so
the run follows the highest-priority remaining work. A large issue resolved mid-batch is worked and
ends the batch.

Under `--dry-run`, stop here after showing the target — under `--batch`, the planned batch and the
sizes behind it.

## Step 2 — Claim and read

Claim the issue and read its body (Where, Fix or Approach, Done when) in as few calls as the CLI
allows. The claim's exit code is authoritative:

- **0** — yours. Proceed.
- **3** — someone else holds it. Re-resolve from Step 1; this is not a failed run.
- **5** — already yours from an unfinished run. Resume: look for that attempt's branch and commits.
- **6** — open blockers. Re-resolve from Step 1, or with an explicit number name them and stop.

## Step 3 — Read the contract

- **`### Where`** is a boundary. Every path it names should appear in the diff, and nothing else.
- **`### Fix`** / **`### Approach`** is a prescription. If it is wrong, say why before diverging.
- **`### Done when`** is the acceptance checklist.

If `### Done when` is missing or empty, write one from the Fix and Where before touching code and
show it to the user. Each item must be checkable by reading the diff or running a command. If you
cannot write one, you do not understand the issue well enough to implement it — say so.

## Step 4 — Branch

Name the branch `<prefix>/<n>-<slug>`: `bug` → `fix/`, `enhancement` → `feat/`, `task` → `chore/`.
`hew pr` infers the issue from the number and checks the prefix against the type.

Reuse a branch already dedicated to this issue (including from an earlier attempt). On a detached
HEAD holding only this issue's work, attach a branch there. Otherwise branch from
`origin/<default>`. Follow the repository's checkout and worktree conventions.

HEAD must be on a local branch before shipping: `hew pr` resolves the PR head from the upstream set
by `git push -u`, and pushing a detached commit sets none. On a local tracker the branch only needs
to be attached and named for the issue.

Under `--batch`, each issue gets its own branch from the same base, committed and pushed before the
next starts, so no PR carries another issue's commits.

## Step 5 — Implement, test-first

Sort each `### Done when` item:

- **Behavioural** — what the code does (a return value, a state change, an error). Write it as a
  test first and see it fail on the missing behaviour, not on scaffolding; then implement.
- **Structural** — what the code is (a call site removed, a pattern absent). Check it against the
  diff with a grep, build, or file read, not a unit test.

Stay inside `### Where`, and stop at the checklist. Configuration, migrations, docs, static assets,
CI manifests, and branch-free wiring may have nothing to test: record `tdd: not_applicable` and
why, rather than skipping silently.

Work discovered along the way goes in the tracker, not this diff: dedup with `hew search`, file
with `--discovered-from <n>`, report the number, carry on.

## Step 6 — Verify

Before anything is pushed:

1. **Every `### Done when` item** — run its test or its check.
2. **The diff covers `### Where`** — `git diff origin/<default>...HEAD --name-only`. A named file
   left untouched means the problem solved is not the one filed; stop and explain.
3. **Every check the project gates on** — run what CI runs on this branch (linters, formatters in
   check mode, type checkers, builds, tests), at the scope CI runs it. With no CI, use the task
   runner, package scripts, pre-commit config, or agent instructions.

A check you could not run (missing tool, credentials, network) is not a pass: name it in the
outcome's `gate` and in `--testing`. A check that fails identically on the default branch is not
this change's doing: confirm it there, record it in `gate`, and carry on.

A failure you cannot fix inside the issue's scope is a `failed` outcome: commit and push the branch
(local tracker: commit), do **not** open the PR, and leave the issue claimed so the next run skips
it at exit 3 instead of retrying.

## Step 7 — Ship

On GitHub:

```bash
git push -u origin HEAD:<prefix>/<n>-<slug>
hew pr --testing 'Added `TestSet_RefusesClosedIssue` in `internal/cli/write_test.go`; `go test ./...` passes'
```

`--testing` is the one thing `hew pr` cannot infer: say what was verified.

On a local tracker, commit on the issue branch, confirm the tree is clean, and stop.

Commits use a conventional subject matching the branch prefix and `Refs #<n>`, never `Fixes #<n>`
([REFERENCE.md](REFERENCE.md)). Review and merge belong to the `finish-issue` skill or the caller.

Under `--batch`, return to Step 1 until the ceiling is reached or the queue is empty, stopping on
the first `failed` issue. Then Step 8.

## Step 8 — Integrate the batch

Skip with fewer than two delivered issues. Each branch was gated alone, so check that they hold
together: on a throwaway `integration/batch-<first>-<last>` branch from `origin/<default>`, merge
each branch in turn with `--no-ff` (one at a time, so a conflict names its pair), then run Step 6's
gate over the union of changed files. Nothing is pushed and no PR comes from it.

A conflict or gate failure does not invalidate the PRs; it reveals an unrecorded dependency. File
it naming the specific pair, with `--discovered-from` both issues (and `--blocked-by` when the order
is clear), and do not fix it inside either PR. The run's status is `integration_failed`.

## Step 9 — Report

One block per issue. On a local tracker the `PR:` line reads
`Merge:   pending — branch committed, not pushed`:

```
#42 fix: Write commands guard against closed targets
  Branch:   fix/42-write-commands-guard-closed
  Tests:    3 added (behavioural), 1 structural check (grep)
  Gate:     go build ./... + go test ./... — passed
  Done when: 3/3 verified
  PR:       #57 (draft)

Discovered: #58 (filed, --discovered-from 42)
```

Under `--batch`, add the integration result and the remaining ready count:

```
Batch: 3 of 3 delivered — 7 ready issues remain
Integration: integration/batch-42-51, gate passed
Checkout left on fix/51-...; local branches fix/42-..., fix/47-..., fix/51-...
```

Always say how many ready issues remain: stopping at the ceiling and draining the queue both end
in `delivered`. When `--json <path>` was given, also write the outcome file.

## Running unattended

Under `--non-interactive`, every branch that would end in a question ends in a reported outcome:

| status | Means |
|---|---|
| `delivered` | Every issue taken was worked and its PR opened (local tracker: branch committed). `batch.remaining` says whether the queue drained or the ceiling ran out. |
| `integration_failed` | Every issue reached a PR, but Step 8 could not merge or gate them together. PRs stay open; the coupling is filed. Not a retry. |
| `failed` | An issue was claimed and worked but did not verify. Branch pushed (local: committed), no PR, still claimed. |
| `no_ready_work` | `hew ready` was empty. |
| `not_eligible` | Ready work exists but none could be taken: all claimed or all untriaged. |
| `error` | The run could not start: not authenticated, not a git repository, dirty tree. |

`reason` is required whenever `status` is not `delivered`. `--batch` always has a ceiling.
