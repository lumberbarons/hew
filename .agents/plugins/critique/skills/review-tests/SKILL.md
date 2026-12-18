---
name: review-tests
description: Reviews tests for issues that coverage tools miss — falsifiability, isolation hazards, dead expectations, tautological assertions, missing edge cases, and unclear test names. Use when asked to review tests, audit a test suite, check test quality, validate test isolation, or check whether tests actually catch regressions. Also invoke when a user says things like "review these tests", "audit tests/", "are these tests any good", "do these tests catch real bugs", "check test isolation", "is this tested", or asks for a quality-level (not coverage-percentage) read of unit, integration, or e2e tests.
---

# Tests Review

Review the tests in scope for quality issues.

> [!IMPORTANT]
> Consult [REFERENCE.md](REFERENCE.md) for the expected output format and level of detail.

You already know what a bad test looks like — assertions that cannot fail, shared state that leaks between cases, a spy that records a value nothing ever inspects, a name that tells a CI reader nothing, an error path nobody exercised. Apply that judgement directly and thoroughly; reading the tests closely is the bulk of the value here.

What follows is only the local policy you could not infer.

## Arguments

Your input may carry flags alongside a path, branch-review request or PR target. Strip the
flags before resolving that target.

- **`--json <path>`** — additionally write a findings file at that path, per [FINDINGS.md](FINDINGS.md). Off by default; the markdown report is unchanged either way.
- **`--inline`** — review in this session instead of delegating to subagents.
- **`--fix`** — explicitly request a review followed by one repair pass.
- **`--report-only`** — return findings without editing, overriding automatic fixing.
- **`--non-interactive`** — ask no questions. Where this skill would otherwise prompt, report the outcome and stop.

## Mode and target

Decide the mode with [REVIEW-MODE.md](REVIEW-MODE.md) before discovering scope or writing
output. The review itself stays read-only; any repair follows that file.

## Scope

For a PR target, review the PR's base/head diff as `REVIEW-MODE.md` describes. Otherwise run
the discovery script in this skill's own `scripts/` directory, with the path if one was given,
or with no argument to scope to the current branch's changes against the default branch:

```bash
bash "<this skill's directory>/scripts/discover-files.sh" [<path>]
```

- **0 with output** — review the listed paths, filtered to test files. Keep the production
  sources in view too: a gap is only visible against the code nothing tests.
- **0 with empty output** — nothing is in scope. Interactively, ask which path to review;
  under `--non-interactive`, report `no_scope` and stop.
- **non-zero** — relay the script's stderr message, then ask which path to review, or under
  `--non-interactive` report `error` with the message and stop.

Say which of these happened in the report and in the findings file's `status`.

Delegate by default; review in this session only with `--inline` or when the harness cannot
delegate. A branch or focused change review goes to one reviewer with the complete diff, the
production sources and the related tests — do not split it among reviewers, even when a path
narrowed the scope. An exploratory audit of a suite may split among reviewers by coherent
subsystem; merge their findings before collapsing patterns. Give every reviewer the severity
rules and the falsifiability requirement below. Reviewers read statically and do not execute
project code.

## Severity, anchored on falsifiability

The driving question for every finding: **what fraction of meaningful regressions in the behavior this test claims to cover would still slip past it?** If the answer is "none," there is no finding.

State the claim concretely — *"if `<specific production change>` were made, this test would still incorrectly pass."* A finding you cannot put in that form is below the bar; drop it. Two exceptions: a P1 tautology (the claim is implicit — nothing can fail it) and an unclear test name (judged on CI readability, not falsifiability).

- **P1** — the test cannot fail, or it masks a known bug: assertions against a freshly-constructed mock; truthiness on an always-truthy value; a simulated event the runtime would dispatch differently; shared state that *actually* causes interference today. Fragile-but-currently-passing shared state is P2.
- **P2** — the test would still pass after deleting a *central* production behavior it claims to verify. Dead expectations (a fake records a value no assertion reads). Loose matching that defeats the point — substring-matching a JSON body where decoding and comparing is what verifies the contract. Real isolation hazards — leaked goroutines or listeners under `t.Parallel`, fragile state that breaks the moment a sibling test lands. Zero coverage on exported/public code in scope. Unclear test names.
- **P3** — the test catches the central regression but a *peripheral* one slips past. Most "could assert more" findings live here: some fields of a struct asserted but not all, one uncovered error branch beside a covered happy path, a nameable missing edge case, zero coverage on internal helpers.

P1 is narrower than it looks, and it is the severity that drifts. **"Cannot fail" is literal: no change to the production code could turn this test red.** A weak assertion is not a tautology. `assert result is not None` against a function that constructs an object is P2 — it checks far too little, but returning `None` would still fail it, so the test does hold one thin claim. Reserve P1 for the test where you can find no production edit at all that breaks it, and for shared state you can show interferes *today* by naming the two tests and the order that makes one fail. If a report carries more than one P1, be suspicious of the second.

The P2/P3 line: does the gap hit the **primary contract** of the thing under test, or a **secondary** aspect a separate test could reasonably own? If the test's name says it verifies X and X is not actually verified, that is P2 — the test is misleading. If X is verified and adjacent Y is not, P3.

On coverage gaps, use the asymmetry: **zero coverage is a strong signal of a real gap; high coverage is a weak signal of quality.** Prefer file- and module-level gaps ("nothing imports or exercises this file") over symbol-level grep, which is too noisy in layered code — a function is not a gap if a higher-level test flows through it. If a real coverage tool has been run, trust it over static heuristics.

## What not to flag

Each of these spends the reader's attention on something they cannot act on, or on a decision they already made:

- **Anything under `testdata/`, `fixtures/`, `__fixtures__/`, or `golden/`.** Those files are input to tests, not tests. A malformed JSON there is usually the point of the case that loads it, and "this fixture is invalid and unreferenced" is a finding every reviewer files and no maintainer wants.
- **A production defect rather than a test defect.** A sentinel compared with `!=` instead of `errors.Is`, a slice aliased where it should be copied — real observations, wrong review. Note them in passing at most; they belong to a code review.
- **One more input for a table that already covers its boundaries.** A parametrized test spanning zero, one, the limit, past the limit, and a negative has done its job. Asking for a further case there is padding, and it lands on the file whose author did the most work.
- **A test being slow.** `sleep` in a test is a real annoyance but not a falsifiability defect. If you raise it at all it is P3, and only alongside something that is.

## Collapse patterns, then cap at ten

When several findings share a root cause — module-scope mocks across four files, fetch stubbed at import time instead of in `beforeEach`, assertions everywhere that check the call happened but not what came back — collapse them into **one** finding that names the pattern, lists every affected location, and prescribes the codebase-wide fix, at the highest severity among them. Keep findings separate when they merely share a category.

Then cap the report at ten. It is a ceiling, not a target. Include every P1, then fill with P2s and P3s by impact. If you cut any, end with `Note: N additional findings omitted (X P2, Y P3) — re-run after addressing these to surface what remains.`

## Confirm the claim, where you can

The reviewers read statically, so every P1 and P2 is still a hypothesis: *"this test would still pass if `<change>`."* A check that was never seen to fail proves nothing, and that includes the reviewer's own claim. Once reviewers return and findings are collapsed, the calling agent (or the session itself under `--inline`) tests each P1 or P2 claim before the cap is applied, so a finding that falls away frees its slot. Run it once per finding, on one representative instance of a collapsed pattern.

1. **Preconditions.** The checkout holds the code that was reviewed, the production file to be edited has no uncommitted changes, and the test can run alone (one test or file, not the suite). If any fails, skip the check: keep the finding and count it unchecked.
2. **Mutate.** Make the edit the claim names. For a P1 with no named edit, remove the body or invert the main condition of the code the test targets. Run only that test, then restore the file with `git checkout -- <path>` and confirm `git diff --quiet -- <path>`. Restore before anything else, including after a failure. A scratch edit never survives this step, and no test is edited to make it work.
3. **Read the result.**
   - Still green — the claim holds. Add `Confirmed by mutation: <edit>` to the finding's explanation.
   - Red — the claim is false. Drop the finding, or re-grade it to what survives (the central change is caught and only a peripheral one slips past: P3).
   - Red or unrunnable for an unrelated reason (build error, missing service) — unchecked.

This is the one place a test review edits production code, and only as an edit it undoes. It does not make this a repair: a production defect it exposes is still reported for a code review, per REVIEW-MODE.md.

## Output

Produce a report following the structure in [REFERENCE.md](REFERENCE.md), including its one-line `Method:` statement of how the tests were read and what was left out. In fix mode,
report unresolved findings in that format and summarize verified repairs separately per
`REVIEW-MODE.md`. Each finding must include:

- **Priority** (P1/P2/P3) in the H3 header
- **Location** (file:line)
- **Explanation** of the problem and why it matters
- **Fix** — concrete prescription. For a quality bug, exactly what changes ("replace the package-level `db` var with a per-test instance built in each test's setup"). For a gap, exactly which scenario or assertion is missing ("add a case where the input slice is nil; the table has only empty and non-empty").
- **Done when** — a criterion verifiable by reading the test file. "TestFoo has no package-level mutable state; all state is initialized inside t.Run or TestFoo itself." NOT "the test is properly isolated."

With `--json <path>`, also write the findings file described in [FINDINGS.md](FINDINGS.md): list every path a finding touches in `files`, and take `pattern` from the vocabulary in [REFERENCE.md](REFERENCE.md). Collapsed findings share one slug.
