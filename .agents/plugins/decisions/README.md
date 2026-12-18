# decisions

Architectural Decision Record (ADR) creation, maintenance, and enforcement tooling for coding
agents (Claude Code, opencode, codex).

## Overview

Research documents capture what was found out before a decision; ADRs capture the *why* behind significant architectural choices — constraints, trade-offs, rejected alternatives — and act as standalone, append-only policy. A spec describes *what* to build and cites the ADRs that constrained it; the ADR itself does not track downstream specs. When decisions live only in Slack threads or a reviewer's memory, future agents re-litigate settled questions or quietly drift from intent. This plugin produces structured, version-controlled ADRs that agents can read and honor.

The process this belongs to is **research → ADR → spec**, weighed against the project's **principles**. Research establishes what is true, the ADR records what was decided given that, and a spec (`lightspec`) says what to build. The principles rank what the project cares about across all of them, so each ADR does not argue the same trade-offs again.

The output is MADR-style (Markdown Architecture Decision Records) with rich frontmatter. ADRs link to other ADRs — via `supersedes`, `superseded-by`, `amends`, `amended-by`, and `related` — and to the research they rest on via `research`, keeping the graph stable and directionally correct. Spec-to-ADR and spec-to-research citation is the responsibility of the spec side.

## Skills

| Skill | Description | Model-Invocable |
|-------|-------------|-----------------|
| `create-principles` | Write or amend `docs/principles.md` — ranked priorities, trust model, accepted risks and non-goals — drafted from what the accepted ADRs already show and confirmed by interview; reports the accepted ADRs the principles argue against and edits none of them | Yes |
| `create-adr` | Create a new `proposed` ADR from a standard MADR template, researching context from the codebase, or refine a proposed one by interviewing the decider about its weak points and writing the answers back; leaves it `proposed` and edits nothing else | Yes |
| `approve-adr` | Review a proposed ADR on substance in a fresh subagent, then accept it: move it to `accepted`, mark the ADRs it supersedes, link the research it cites back, update the index and register it in the repository's active agent instructions | Yes |
| `create-research` | Investigate a question and record it in `docs/research/NNNN-slug.md` with per-finding confidence and cited sources, in a script-enforced format, ahead of an ADR or a spec | Yes |
| `review-policy` | Review a code change (working diff, PR, or path) against the accepted ADRs and report violations, invariant erosions, drift toward rejected options, and driver-shift candidates for ADR revisit | Yes |

## Usage

Skill names are agent-neutral. Agents that resolve skills by name (opencode, codex) call them
directly; Claude Code prefixes the plugin name (`/decisions:create-adr`).

```
create-principles               # draft the principles from the accepted ADRs, then interview
create-principles we no longer defend against a compromised worker

create-adr use Postgres for the event store instead of DynamoDB
create-adr adopt trunk-based development with short-lived feature flags
create-adr replace the custom retry wrapper with Temporal workflows

create-adr refine 7             # interview the decider about proposed ADR-0007, then write the answers back
approve-adr 7                   # review ADR-0007 in a fresh subagent and, if it passes, accept it

create-research does the nightly export lose rows when the database fails over
create-research compare SQS and Redis lists against our job-loss requirement

review-policy                   # review the current working diff against all accepted ADRs
review-policy main...HEAD       # review a specific ref range
review-policy PR#42             # review a pull request
review-policy --adr ADR-0007    # review the diff against a single ADR
```

If `create-adr` is called without an argument, it asks what decision to record. Asked to refine an ADR, `create-adr` takes a path or number, as does `approve-adr`. Given neither, both consider only `proposed` ADRs: they take the only one without asking, ask among several, and stop if there is none; `approve-adr` never runs automatically after `create-adr`. `create-research` turns a "which should we pick?" request into research on what is true and leaves the choice to `create-adr`; a bare topic ("research caching") gets a short round of questions before anything is written. If `review-policy` is called without an argument, it defaults to the working diff against the repo's base branch.

## Template Structure

Every ADR follows MADR conventions:

- **Frontmatter** — `id`, `title`, `status` (`proposed`, `accepted` or `superseded`), `date`, `deciders`, `supersedes`, `superseded-by`, `amends`, `amended-by`, `related`, `research`, `tags`
- **Context and Problem Statement** — forces in play, constraints, the problem
- **Decision Drivers** — the criteria that matter
- **Considered Options** — options under evaluation, with one-line summaries
- **Decision Outcome** — the one decision, in a sentence a change can be checked against; which option won, and the driver each rejected option failed
- **Consequences** — positive, negative, and risks accepted
- **Implementation Notes** — the invariants future code must keep, each checkable against a diff, and what would prompt a revisit
- **References** — links to discussions, PRs, prior ADRs, and the research the decision rests on

A per-option **Pros and Cons of the Options** section is optional, as in MADR: the checker accepts it between Consequences and Implementation Notes for projects that keep it, but the template leaves it out so that the reasons an option lost are stated once, in the Decision Outcome.

## One decision per ADR

An ADR records one decision: what was chosen over what, for which reasons, at what cost, and the invariants future code must keep. If part of the outcome could be reversed while the rest stands, it is a second decision and gets its own ADR. How the decision is built (interfaces, file layouts, sequences, test plans) belongs in the spec that cites it, because everything in an accepted ADR is binding policy that only a new ADR can change. `create-adr` scopes each ADR this way before writing, refining an ADR with `create-adr` asks first about anything bundled in, and `approve-adr` sends back an ADR that holds more, with the fix being to cut. `adr.py check` warns, without failing, when a body runs past a page or two.

## Superseding and amending

When a new decision replaces an earlier one whole, it `supersedes` it: on acceptance the old ADR becomes `superseded` and stops binding. When it replaces only part of an earlier ADR, typically one that bundled several decisions, it `amends` it and quotes the lines it replaces: on acceptance the old ADR stays `accepted`, gains `amended-by`, and keeps binding apart from those lines. An ADR never supersedes a whole record and then adopts the rest of it back by reference, which would leave binding policy inside a document marked superseded.

## Principles

`docs/principles.md` sits above the ADRs. Its ranked priorities settle conflicts between drivers, its trust model decides what a review may treat as attacker-controlled input, and its accepted risks and non-goals are things no ADR or spec needs to defend against. `create-adr`, `approve-adr`, `review-policy`, lightspec's `draft-spec` and `approve-spec`, and critique's `review-code` read it when it exists. It weighs drivers and does not override policy: an accepted ADR that conflicts with a principle still binds until a new ADR amends or supersedes it, and `review-policy` reports the conflict as a driver shift. Only the user changes the file, through `create-principles`, which also reports the ADRs a change argues against.

## ADR Directory Convention

The skill looks for an existing ADR directory in this order:

1. `docs/adr/` (if it exists)
2. `docs/decisions/` (if it exists)
3. `docs/adrs/` (if it exists)
4. Asks the user, defaulting to `docs/adr/`

## ADR ↔ spec relationship

ADRs do not track the specs that inherit their constraints. Specs cite ADRs; ADRs cite other ADRs and research. This keeps ADRs stable (accepted decisions are append-only history) and puts the maintenance burden on the churning side, where it belongs. To find which specs a given ADR constrains, grep the specs for the ADR id.

## Research ↔ ADR relationship

Research is upstream: an ADR cites the research it rests on by `RES-NNNN` id in its `research` frontmatter, and `approve-adr` adds the ADR's id to each cited document's `related` once the ADR is accepted so the link can be followed from either end. Both are append-only records with stable ids, so a link in each direction does not rot. Specs are the exception: they cite research from a `## Research` section, and research never links to a spec.

Research is cited only when its status is `complete`; `superseded` research is followed to its replacement, and a `Revisit When` condition that has been met makes the research stale.

## Research directory convention

`create-research` uses `docs/research/` if it exists, else `research/`, else creates `docs/research/`. Documents are numbered `NNNN-slug.md` with ids `RES-NNNN`, and the format is enforced by a checker script.

## Registration in agent instructions

`approve-adr` appends (or updates) an `## Architectural Decisions` section in the repository's active agent instructions when it accepts an ADR, listing each accepted ADR with a one-line "when this applies" description. It checks `AGENTS.md`, `AGENTS.override.md`, `CLAUDE.md`, and configured repository instruction paths/globs, preserving existing shared imports or links. Registration follows the files each agent actually loads; an inactive default alone is insufficient. If the repository has no instruction convention, it creates `AGENTS.md`. A `proposed` ADR is never registered, and an ADR that is superseded loses its row: only what binds is listed.

## Lifecycle

`create-adr` writes the ADR as `proposed`, which is not policy: `review-policy` ignores it and nothing else is edited. Refining it with `create-adr` is an optional interview that sharpens it. `approve-adr` is the gate: a fresh, read-only subagent reviews it without the conversation that wrote it, and only on an approving verdict does the calling agent accept it. Acceptance moves `status` and `date`, marks any ADR it `supersedes` as `superseded` (naming this one in `superseded-by`), names this one in the `amended-by` of any ADR it `amends`, adds this ADR's id to each cited research document's `related`, updates the index and registers it. Both steps run only because a person asked; an author who approves their own work has not been reviewed. Once accepted an ADR is append-only: a changed mind is a new ADR that supersedes it, or amends the part that changed.
Policy reviews use parallel reviewers when delegation is available and review the same ADRs sequentially when it is not.

## Bundled Resources

ADR scaffolding requires `bash` and `jq` on PATH. Policy diff reviews require
`git`, and PR reviews additionally require an authenticated `gh` CLI.

### Scripts

| Script | Language | Purpose |
|--------|----------|---------|
| `init-adr.sh` | Bash | Create an ADR file from the MADR template with auto-numbered ID and today's date |
| `adr.py` | Python (stdlib) | `check` validates an ADR against the template (`--ready` adds what acceptance needs) and warns when one runs long; `status` accepts a proposed ADR; `backlinks` marks superseded and amended ADRs and links cited research back |
| `research.py` | Python (stdlib) | `new` writes a numbered research skeleton; `check` validates a filled document |

### Assets

| File | Purpose |
|------|---------|
| `adr-template.md` | MADR-format ADR template with all sections and frontmatter |
| `example-research.md` | A filled research document, written to be imitated; it must pass the checker |

`create-research`'s evals, with the fixture repo they run against, live in the marketplace repo at `evals/decisions/create-research/`; they are not installed with the plugin.
