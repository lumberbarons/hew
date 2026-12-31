---
id: ADR-0002
title: Represent Forgejo epics as dependencies
status: accepted
date: 2026-12-31
deciders: [lumberbarons]
supersedes: []
superseded-by: []
amends: []
amended-by: []
related: [ADR-0001]
research: [RES-0001]
tags: [forgejo, backend, epics, dependencies]
---

# ADR-0002: Represent Forgejo epics as dependencies

## Context and Problem Statement

Hew is to gain a Forgejo backend. Its epics are parent and child links: `epic status`, `--parent`, next-child selection and the guard on closing an epic all read them. GitHub stores them as native sub-issues and the local tracker stores them itself. Forgejo has no sub-issues, only issue dependencies (RES-0001 F2). How does hew record on Forgejo that one issue is the child of another?

The encoding is written into users' trackers, so changing it later means migrating their data.

## Decision Drivers

- A person using Forgejo's web UI can see and edit an epic's children without hew.
- Epic links survive edits to an issue body, whether made by `hew set --body-file` or in the web UI.
- Listing open issues with their epics adds no requests beyond the dependency read each open issue already needs on Forgejo (RES-0001 F6).
- An epic is one issue, with no second object that hew must create, rename and close in step with it.
- Milestones and labels outside hew's conventions stay the user's. Forgejo allows one milestone per issue, and hew reads any label it does not know as an area.
- Commands keep one meaning for epics and children on every backend, including the refusal to close an epic with open children.
- Epics are never worked directly: `ready` excludes them and `start` refuses them, so blockers on an epic affect little in hew.

## Considered Options

1. **Dependencies of an `epic`-labelled issue** — the epic depends on each of its children.
2. **A marker in the child's body** — the child names its parent in a line hew maintains.
3. **A milestone per epic** — the epic's children are the issues assigned to its milestone.
4. **A label per epic** — each child carries a label naming its epic, such as `epic/12`.
5. **No epics on Forgejo** — epic commands and `--parent` refuse on this backend.

## Decision Outcome

Chosen option: **Dependencies of an `epic`-labelled issue**

In the context of a Forgejo backend, facing a forge with no parent and child links, we chose to read every dependency of an `epic`-labelled issue as its child, over a body marker, a milestone or label per epic, or dropping epics, to get links that people can see and edit in Forgejo, accepting that an epic there cannot have ordinary blockers.

Visibility, durability and keeping an epic to one issue decided it. The links appear in Forgejo's own dependency list, live outside the body, and join the two issues directly. Forgejo also refuses to close an issue with open dependencies (RES-0001 F4), which matches hew's guard on epics.

The body marker would have let epics keep blockers, but it fails on visibility and durability: any body edit can remove it. A milestone or label per epic is visible and durable, and would also have let epics keep blockers. Each adds a second object to keep in step with the epic. A milestone also takes the only one an issue can have, and a label per epic fills the space hew leaves for areas. Keeping those free was worth more than blockers on epics, which affect little. Dropping epics fails the driver that commands mean the same on every backend.

This applies to Forgejo only. GitHub and the local tracker keep their existing parent and child links.

## Consequences

### Positive

- Epics made in Forgejo's web UI, with the label and dependencies, work in hew without a repair step.
- Epic progress includes closed children, because Forgejo returns a dependency's state with it.

### Negative

- An epic cannot be blocked by an issue that is not its child. Hew has to refuse that on Forgejo while allowing it elsewhere.
- `hew close --force` cannot close an epic with open children, because Forgejo rejects the close.
- On Forgejo the `epic` label carries the hierarchy. On GitHub, having sub-issues is enough to make an issue an epic.
- Forgejo shows each child as blocking its epic, which reads oddly to someone who does not know the convention.

### Risks

- Adding or removing the `epic` label outside hew turns an issue's blockers into children, or the reverse. It would show up as unexpected `epic status` output; restoring the label restores the meaning, because the links are unchanged.
- Forgejo does not enforce one parent per issue, so two epics can depend on the same child. Hew has to choose one predictably and warn.

## Implementation Notes

- On Forgejo, a dependency of an `epic`-labelled issue is always a child, and a dependency of any other issue is always a blocker. No other signal, including the title or body, changes that.
- Hew never turns an existing blocker into a child as a side effect. Making an issue an epic is refused while it has ordinary blockers.
- Blocking an epic is refused on Forgejo with an error that explains why; it is never silently recorded as a child.
- Cycle checks on Forgejo cover parent and child links together with blockers, since both are the same kind of edge there.
- Reads never repair a conflicting hierarchy. They normalize it deterministically and warn.
- Revisit if Forgejo ships native sub-issues, or if blocked epics turn out to matter in practice.

## References

- [RES-0001: How could hew add a Forgejo backend?](../research/0001-how-could-hew-add-a-forgejo-backend.md)
- [ADR-0001: Add a discovery issue type](0001-add-discovery-issue-type.md) sets the rules keeping ideas out of epic relationships, which apply here unchanged.
- [Issue model](../../internal/model/issue.go) defines epic classification and readiness.
- [Close workflow](../../tracker/close.go) holds the open-children guard.
- [Hew design](../../DESIGN.md) describes epics and read-path normalization.
