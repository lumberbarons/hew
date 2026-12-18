# Principles

This file holds the project-wide trade-offs that individual ADRs and specs should not argue
again. When drivers conflict, the ranking below settles it. Accepted ADRs still bind until a new
ADR changes them. A new ADR or spec that goes against a principle says which one and why.

## Priorities, in order

1. **<FILL: the outcome the project exists for, as a claim a decision could lose to.>**
   <FILL: why it comes first, and what it outranks.>
2. **<FILL: the next priority.>** <FILL: why, and what gives way to it.>

<FILL: one worked example of the ranking settling a conflict: "So shipping X outranks Y.">

## Trust model

<FILL: who and what the project trusts, and who, if anyone, it treats as an adversary. What its
checks and boundaries guard against: mistakes, or malice. Delete this section if the project has
no trust boundary worth stating.>

## Accepted risks

- **<FILL: a risk the project knowingly carries.>** <FILL: why it is accepted.>

## Non-goals

- **<FILL: something the project will not do or defend against.>** <FILL: why, if not obvious.>

## Using this file

- **ADRs and specs.** A driver that defends against an accepted risk or serves a non-goal does
  not count. Don't cite it, and don't add machinery for it.
- **Reviews.** What the trust model trusts is not attacker-controlled input. A finding that only
  defends an accepted risk or a non-goal is not a finding.
- **Changes.** The maintainers decide what this file says. Propose an edit rather than working
  around it.
