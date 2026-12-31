---
id: RES-0001
title: "How could hew add a Forgejo backend?"
status: complete
date: 2026-12-31
authors: []
supersedes: []
superseded-by: []
related: [ADR-0001, ADR-0002]
tags: [forgejo, backend, issues, pull-requests]
---

# RES-0001: How could hew add a Forgejo backend?

## Research Question

Can hew's issue and pull-request interfaces be implemented over Forgejo's API with their
current guarantees, and where they cannot, what is missing and what in hew has to change?

## Context

hew has a GitHub backend and a local one behind `gh.IssueStore`, but a checkout whose
remote is a Forgejo instance can use neither GitHub's path nor `hew pr`. Forgejo has
issues, labels, dependencies and pull requests, so it looks like a natural third backend.
The answer determines whether this is a new client or also a change to how hew models
epics, close reasons and repository identity.

## Scope

### In scope

- Forgejo's REST API against every method of `IssueStore` and `PullRequests`
- Backend selection, repository identity and credentials in hew
- Reusable Go clients

### Out of scope

- Gitea, GitLab and other forges; Forgejo-derived behaviour was not tested on Gitea
- Migrating a tracker into or out of Forgejo
- Forgejo Actions equivalents of `examples/auto-triage.yml`

## Method

Read hew's interfaces, REST client, backend selection and `DESIGN.md`. Read Codeberg's
published API schema (a 17.0.0 development build) and Forgejo's source at commit
`38cd622`. Ran a disposable Forgejo 17.0.2 container with SQLite and default settings,
using throwaway users, and called the API with `curl`; most behaviours were observed
once. Probed go-gh's remote parser with a short Go test, and ran a build of hew in an
empty checkout with a Forgejo origin.

No Forgejo client was written and hew's conformance suite was not run against Forgejo.
No real repository was written to. Latency was measured only over loopback.

## Findings

### F1 — The store interface fits, but backend selection and identity assume GitHub (confidence: High)

`IssueStore` and `PullRequests` are separate interfaces, and a second `IssueStore` already
exists, so commands do not need to know the backend [S1]. The code around them does:

- `Detect` reports GitHub for anything that is not local, and `Open` rejects a remote whose
  host is not `github.com` [S2].
- `gh.Repo` is owner and name with no host [S1]. Checkpoints bind to that string, so two
  hosts with the same `owner/name` would be indistinguishable.
- `pr.Open` refuses any backend other than GitHub, and the CLI derives its backend from a
  local-or-not boolean [S3].
- `.hew/config.json` accepts only `local` and `github`; an unknown name is an error [S2].

In a checkout with a Forgejo origin, `hew config` and `hew ready` both exited 1 with "none
of the git remotes configured for this repository point to a known GitHub host" [S4].

### F2 — Forgejo has no sub-issues, so hew's epics have no native home (confidence: High)

The published schema has no parent or sub-issue endpoint and no such field on an issue
[S5], and a search of the API, model and service source found none [S6]. The feature
request is open [S7]. Three implementation pull requests, all titled WIP, are closed
[S8] [S9] [S10].

hew needs parent and child links for epics, `epic status`, `--parent` and epic closing. Two
encodings are possible. This part is analysis, not something tested in hew:

- **Dependencies on an issue labelled `epic`.** The epic depends on each child. Links are
  visible and editable in Forgejo's UI, and hew already labels the epics it creates. But an
  epic could then have no ordinary blockers, Forgejo would not enforce a single parent, and
  each child would report that it blocks the epic.
- **A marker in the child's body.** Dependencies keep one meaning, but hew must preserve the
  marker through every body edit, and the link has no UI.

### F3 — Dependencies map onto blockers, but the endpoint enforces less than GitHub's (confidence: High)

`/issues/{index}/dependencies` lists, adds and removes blockers. On 17.0.2 [S4]:

- A self-dependency was accepted (201). An issue in that state cannot be closed.
- A two-issue cycle was rejected; a three-issue cycle was accepted. hew's mandatory
  client-side cycle check is therefore still needed.
- Adding an existing edge, removing a missing one, and a two-issue cycle all returned
  **500**, not a 4xx. hew requires idempotent edge writes, so a client must read the
  relationship back instead of trusting the status, and must not blindly retry 500s.
- The body must include `index`, `owner` and `repo`; `index` alone returned 404.

The source has only the duplicate and reverse-edge checks, and v15.0.15 and v17.0.5 have
the same two [S6]. Repositories can also disable dependencies, which makes the endpoints
return 404 [S6].

### F4 — Forgejo refuses to close an issue that has open blockers (confidence: High)

Closing a blocked issue returned 412, "cannot close this issue because it still has open
dependencies" [S4]. GitHub's client has no equivalent case. Consequences observed or
following directly:

- Merging a pull request with `Fixes #2`, where #2 was blocked, succeeded and left #2 open
  with no API error [S4]; the merge code explicitly allows this [S6].
- `hew close` on blocked work, including closing as a duplicate, needs a typed refusal or
  has to remove the edges first.
- If epics are encoded as dependencies (F2), `hew close --force` on an epic with open
  children would hit the same refusal.

### F5 — Close reasons are not stored (confidence: High)

The issue schema has no state reason [S5]. Closing with `state_reason: not_planned` returned
201 and the field was silently dropped [S4]. hew records completed, not planned and
duplicate, and shows the reason. Its closing comment would survive; the structured reason
would need a label or comment convention, or be reported as unknown.

### F6 — Listing costs one extra request per issue (confidence: High)

There is no GraphQL endpoint in the schema, and a listed issue carries neither its
dependencies nor a count of them [S5]. A client cannot skip unblocked issues as hew's
GitHub REST path does, so `ready` needs one dependency request for every open issue, plus
one list request per page. The default page cap is 50 and an instance can change it; asking
for 100 returned 50 [S4].

Reading dependencies for 50 issues took 0.26 s sequentially and 0.15 s with eight in
parallel, over loopback [S4]. That shows the server work is small; it says nothing about
a remote instance, where round trips dominate.

### F7 — The remaining issue operations work with adaptations (confidence: Medium)

Observed on 17.0.2 [S4]:

- **Labels.** Creating an issue takes label IDs, not names; names returned 422. Adding a
  label by name works, but an unknown name is ignored with a 200. Removing a label by name
  is case-sensitive while adding is not. Duplicate label names are allowed.
- **Assignees.** The issue PATCH replaces the whole set, and the schema has no endpoint to
  add one, so `AddAssignee` is a read then a write. An unknown user returned 500. No
  conditional write was found: an `If-Unmodified-Since` header was ignored. `start` would
  therefore keep the check-then-act guard it has on GitHub.
- **Search.** The repository list accepts `q` and returns a total. A new issue was missing
  immediately and present two seconds later. With the default indexer, a search for
  `needle7` also returned issues containing other `needle` numbers, and `zeb` did not match
  `zebra`. The indexer is configurable per instance, so this will vary.
- **Listing.** Label and state changes were visible at once in the unsearched list.

### F8 — `hew pr` can work, with different draft and closing rules (confidence: High)

Creating, finding and updating pull requests all have endpoints [S5]. Two differences
matter:

- **Draft is a title prefix.** Creation has no draft field [S5]. A `WIP:` title reported
  `draft: true`, and removing the prefix cleared it [S4]. The prefixes are configurable
  [S6]. `UpdatePullRequest` replaces the title and promises to preserve draft state, so it
  must keep the prefix.
- **Closing applies on any base branch.** A pull request containing `Fixes #5` closed #5
  when merged into a non-default branch [S4]. Closing keywords are documented and can be
  customised by the administrator [S11].

### F9 — hew needs its own HTTP client and a credential source (confidence: Medium)

go-gh builds `https://<host>/api/v3/` for hosts other than github.com [S12]; Forgejo serves
`/api/v1`. Its remote parser handled SSH and HTTPS remotes but dropped the port and
rejected an instance served under a sub-path [S4]. The API base URL therefore cannot always
be derived from the remote and needs explicit configuration.

The Go SDK, `forgejo-sdk` v4, is MIT-licensed and requires Forgejo 15.0.11 or later [S13].
A search of its source found no issue-dependency calls, so the central part of this backend
would be hand-written either way.

There is no counterpart to reusing `gh`'s login that is clearly safe to depend on. The `fj`
CLI keeps logins in a `keys.json` under its data directory and refreshes them itself [S14];
its authentication page documents no command that prints a token. That page was the only
documentation checked. A token with `write:issue`, `write:repository` and `read:user` was
enough for every call tested except creating the repository [S4].

## Open Questions

- Which epic encoding to use (F2). This is the main design decision.
- Where the token comes from: an environment variable, `git credential`, `fj`'s file or a
  hew-owned setting. `git credential` was not tested.
- How a checkout is recognised as Forgejo: explicit configuration, or probing the remote's
  `/api/v1/version`. Probing would send a request to an arbitrary host.
- How long `ready` and `prime` take against a remote instance with a realistic number of
  open issues.
- The oldest Forgejo version to support. Only 17.0.2 was run.
- Whether Forgejo would accept fixes for the self-dependency and the 500 responses.

## Conclusions

A Forgejo backend is feasible. The evidence supports a separate `internal/forgejo` client
that implements `IssueStore` and `PullRequests` over REST, instead of extending the go-gh
client: the base URL, relationship model, error statuses and draft rules all differ.
hew's existing conformance suite is the natural acceptance test.

Most operations translate. Three things do not, and need a decision before code: epics have
no native representation (F2), close reasons have nowhere to live (F5), and a blocked issue
cannot be closed (F4).

The findings suggest this order of work:

1. Decide the epic encoding, close-reason handling, credentials and selection in an ADR.
2. Add a host to repository identity and make backend selection three-way, with no change
   in GitHub behaviour.
3. Build the issue store and run it through the conformance suite.
4. Add pull requests, then `init`, `config`, the primer wording and documentation.

On epics, the evidence leans towards dependencies on an `epic`-labelled issue, because the
links stay visible in the web UI and Forgejo's own close refusal matches hew's guard on
epics with open children. Its cost is that epics lose ordinary blockers. Choosing is a
decision for the ADR.

## Sources

- S1 — [internal/gh/client.go](internal/gh/client.go) — codebase — accessed 2026-12-31
- S2 — [tracker/open.go, with tracker/detect.go and internal/local/select.go](tracker/open.go) — codebase — accessed 2026-12-31
- S3 — [pr/pr.go, with internal/cli/write.go](pr/pr.go) — codebase — accessed 2026-12-31
- S4 — [Disposable Forgejo 17.0.2 container, go-gh parser probe and local hew build](https://codeberg.org/forgejo/forgejo/src/tag/v17.0.2) — experiment — accessed 2026-12-31
- S5 — [Forgejo API schema served by Codeberg](https://codeberg.org/swagger.v1.json) — primary — accessed 2026-12-31
- S6 — [Forgejo source at 38cd622: models/issues/dependency.go, routers/api/v1/repo, services/pull/merge.go](https://codeberg.org/forgejo/forgejo/src/commit/38cd622e17cc1cb219827ba9ab8d02d74301e096/models/issues/dependency.go) — primary — accessed 2026-12-31
- S7 — [Forgejo issue 5448: Sub-issues](https://codeberg.org/forgejo/forgejo/issues/5448) — primary — accessed 2026-12-31
- S8 — [Forgejo pull request 6267: Add sub-issues](https://codeberg.org/forgejo/forgejo/pulls/6267) — primary — accessed 2026-12-31
- S9 — [Forgejo pull request 10601: subissues implementation](https://codeberg.org/forgejo/forgejo/pulls/10601) — primary — accessed 2026-12-31
- S10 — [Forgejo pull request 10930: Sub Issues Implementation](https://codeberg.org/forgejo/forgejo/pulls/10930) — primary — accessed 2026-12-31
- S11 — [Forgejo documentation: linked references](https://forgejo.org/docs/latest/user/collaboration/linked-references/) — primary — accessed 2026-12-31
- S12 — [go-gh v2.17.0 pkg/api/rest_client.go](https://github.com/cli/go-gh/blob/v2.17.0/pkg/api/rest_client.go) — primary — accessed 2026-12-31
- S13 — [forgejo-sdk repository and source](https://codeberg.org/mvdkleijn/forgejo-sdk) — primary — accessed 2026-12-31
- S14 — [forgejo-cli src/keys.rs and its Authentication wiki page](https://codeberg.org/forgejo-contrib/forgejo-cli/src/branch/main/src/keys.rs) — primary — accessed 2026-12-31

## Revisit When

- Forgejo merges sub-issues, or adds dependencies or their counts to the issue payload.
- Forgejo adds a close reason, or changes the statuses returned by the dependency endpoints.
- hew gains another remote backend, or changes how it identifies a repository.
