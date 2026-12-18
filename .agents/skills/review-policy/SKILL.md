---
name: review-policy
description: Reviews a code change against the accepted Architectural Decision Records (ADRs) in the project, flagging violations, erosions of invariants, and drift toward rejected alternatives. Use when the user asks to check a change against ADRs, verify a PR respects architectural decisions, audit whether a diff honors policy, or phrases like "does this respect our ADRs", "is this change on-policy", "will this violate ADR-0007", "review this branch against our decisions", "check policy compliance". Also invoke proactively before merging a PR that touches code areas governed by prior ADRs.
---

# Policy Review

Review a code change against the project's accepted ADRs. An ADR is policy: drivers, chosen option, rejected alternatives, and invariants the decision asked future code to respect. This skill reads the change, identifies which ADRs apply, and reports where the change **violates**, **erodes**, or **drifts toward rejected options** — and, secondarily, where a driver may have **shifted** enough that the ADR itself should be revisited.

This skill does **not** grade code quality, test coverage, or style — those belong to `review-code`, `review-tests`, and `review-docs`. It judges the change *against recorded decisions*.

> [!IMPORTANT]
> Consult [REFERENCE.md](REFERENCE.md) for the expected output format and level of detail.

## Input

- **Change scope** (optional): a git ref range, a PR number or URL, a commit, or a path.
  Default: the working diff against the default branch. A path is a current-state review,
  not a diff review; say so in the report.
- **ADR filter** (optional): an ADR id like `ADR-0007` or a tag like `storage`. Default:
  all accepted ADRs.

If the scope is ambiguous, ask once, then proceed. If the diff is empty, say there is
nothing to review and stop.

The ADR directory is the first that exists of `docs/adr/`, `docs/decisions/`,
`docs/adrs/`. If none does, stop: there are no ADRs to review against.

## What counts as a finding

A finding must trace back to a specific claim in a specific accepted ADR, not to the
reviewer's taste. Every finding cites (a) the ADR id, (b) the section or claim of the ADR
it traces to, and (c) the file:line in the change. If you cannot supply all three, omit it.

The four categories are **not** interchangeable:

1. **Violation** — the change does what an ADR explicitly rejected, or fails an invariant
   it required. Use only when the mismatch is textual (the ADR said X, the change does
   not-X).
2. **Erosion** — the change weakens a required invariant without breaking it outright. The
   ADR said "every service must emit a `request_id`"; a new handler does not.
3. **Drift** — the change moves the codebase toward a rejected option without crossing the
   line, such as a new DynamoDB-backed store "just for this feature" when the ADR chose
   Postgres and rejected DynamoDB.
4. **Driver shift** — the change reveals that one of the ADR's drivers no longer holds.
   Not a complaint about the change: a signal that the ADR is a candidate for revisit.

Only **accepted** ADRs bind; ignore `proposed` and `superseded` ones unless the user
asks. An accepted ADR with `amended-by` still binds, except for the lines each accepted
amendment quotes as replaced: read the amendment alongside it, let it govern where they
disagree, and cite it for anything it replaced. An ADR filter brings in the amendments of
any ADR it selects.

An ADR's invariants are in its Implementation Notes; its rejected options and why they
lost are in Considered Options and Decision Outcome.

If the ADR is silent or vague on the point the change touches, say so ("ADR-0007 does not
speak to this case") rather than invent a rule. Hallucinated ADR intent is worse than no
finding.

Read `docs/principles.md` if it exists, as context rather than policy: no finding traces to a
principle alone. Where an ADR's invariant or rejected option conflicts with a principle, the
ADR still binds, so a change that breaks it is still a violation; report the conflict as a
driver shift, a candidate for amending the ADR.

## Review

Read the accepted ADRs and decide which the change engages. List them in the report header
as applicable, possibly applicable (with the weak link) and out of scope, so the reader can
catch one that was wrongly skipped. With many applicable ADRs, review them in parallel
subagents if your harness has them; each finding still needs its three citations.

- **Collapse within an ADR**: hunks that conflict with the same ADR in the same way are one
  finding with a location list, at the highest severity of the set.
- **Do not collapse across ADRs**: findings that trace to different ADRs stay separate,
  since they carry different remediation paths.

## Severity

- **P1 — Violation of an accepted ADR.** Blocks merge unless the author supersedes or
  amends the ADR first.
- **P2 — Erosion of an invariant, or significant drift toward a rejected option.** The ADR
  is not textually violated, but the change weakens it or gives the rejected path a
  foothold.
- **P3 — Minor drift, or a driver-shift candidate.** Worth flagging, not blocking. Every P3
  states *why* it matters, grounded in the ADR.

If you cannot state a concrete consequence grounded in the ADR, omit the finding.

## Output

Follow [REFERENCE.md](REFERENCE.md). Start with the change scope, the ADRs considered and
a summary line; then the findings, sorted by priority and within a priority by category
(violation, erosion, drift, driver shift), each with its ADR id, ADR section, location,
explanation, fix and done-when. Name each applicable ADR that produced no findings under
"On-policy ADRs". End with a **Driver Shifts** section when there are any: a prompt to
consider superseding or amending the ADR, not a complaint about the change.

If there are no findings, say so plainly and list the ADRs reviewed. Do not pad a clean
review.
