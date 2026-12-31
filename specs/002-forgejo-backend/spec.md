# Forgejo Backend

**Slug**: `002-forgejo-backend`
**Created**: 2026-12-31
**Status**: Accepted

## Description

A maintainer whose repository lives on a Forgejo instance can use hew there the way they use it on GitHub: find ready work, claim it, organise it into epics, and open the pull request that closes it. Today hew refuses such a checkout, so the only choice is a local tracker that nobody can see on the forge. The maintainer names their instance once, and every checkout from that host then works with the same commands and conventions.

## Prior Decisions

- [ADR-0001 Add a discovery issue type](../../docs/adr/0001-add-discovery-issue-type.md) — ideas behave the same on Forgejo: explicit discovery claims, no place in the ready queue, and no epic relationships.
- [ADR-0002 Represent Forgejo epics as dependencies](../../docs/adr/0002-represent-forgejo-epics-as-dependencies.md) — a dependency of an `epic`-labelled issue is its child and any other dependency is a blocker; epics cannot be blocked, existing blockers never become children, and cycle checks cover both kinds of link.

## Research

- [RES-0001 How could hew add a Forgejo backend?](../../docs/research/0001-how-could-hew-add-a-forgejo-backend.md) — F1 (High): selection and repository identity assume GitHub. F3 (High): repeated or missing dependency edits return 500, self-dependencies and longer cycles are accepted. F4 (High): a blocked issue cannot be closed, and a merge leaves it open silently. F5 (High): close reasons are dropped. F6 (High): each listed issue needs its own dependency read. F7 (Medium): label, assignee and search differences. F8 (High): drafts are a title prefix and closing keywords act on any base branch. F9 (Medium): hew needs its own client and token source.

## Out of Scope

- Gitea and other forges, even where their API looks compatible.
- Migrating into or out of a Forgejo tracker. `hew migrate` refuses in a Forgejo checkout.
- Naming another Forgejo repository on the command line. `--repo` keeps meaning GitHub.
- Detecting Forgejo by contacting a remote's host.
- Storing or issuing tokens, or an interactive login.
- Instances whose SSH host name differs from their web host name.
- A Forgejo Actions version of the auto-triage example.

## Assumptions

- The setting is the git config key `hew.forgejoUrl`. It can be set for one clone or globally, and can hold several instances. A checkout uses Forgejo only when the host of its `origin` matches a configured URL, so a global setting leaves GitHub checkouts alone.
- An active local tracker in `.hew` still wins over a Forgejo remote, as it does over a GitHub one.
- `FORGEJO_TOKEN` applies to whichever configured instance the checkout matches. Someone using several instances relies on git's credential helper instead, which looks credentials up by host.
- A git credential helper returns an access token as the password, and Forgejo accepts it the way hew sends it. RES-0001 did not test this, so WI2 has to prove it.
- URLs must use HTTPS, except on a loopback address, so a token is never sent in clear text over a network.
- Supported versions are the ones CI tests: the Forgejo 15 series, taken to be the current long-term release, and 17. RES-0001 ran only 17.0.2.
- Draft pull requests use the default `WIP:` prefix, and closing keywords are the defaults. An instance that customises either is not detected.
- In list-shaped output, an open issue whose only epic is closed shows no parent, because finding it would cost another request per issue. Reading that issue on its own does show the parent.
- An issue that gained the `epic` label from its first child keeps it when it has no children left. On GitHub such an issue goes back to being ordinary. Removing the label automatically could undo an epic that was created empty on purpose, and would turn any dependency added later into a blocker.
- When dependencies are turned off for a repository, reads continue with a warning, because the forge itself treats no issue as blocked.

## User Stories

### US1 — Point hew at my Forgejo instance

As a maintainer with a self-hosted Forgejo, I want to name my instance once so that hew works in every checkout from it without putting my token at risk

I set the instance URL in git config, which a clone cannot bring with it, and supply a token through `FORGEJO_TOKEN` or my existing git credential helper. A repository I clone from someone else must never be able to choose where my token goes. If I have not configured the instance, hew says which setting to add and sends nothing.

### US2 — Work the queue

As an agent or maintainer, I want ready, start, create, set, search and close to behave as they do on GitHub so that existing loops and exit codes work unchanged

Blocked work stays out of `ready`, and a claim held by someone else gives the same exit code. Forgejo refuses to close a blocked issue, so hew says which issues block it before posting anything. The reason for closing is kept in the closing comment, since Forgejo has no field for it.

### US3 — Organise work into epics

As a maintainer, I want epics and their children to work in hew and in Forgejo's web UI so that I can plan from either

An epic lists its children as dependencies, and one I assemble by hand in the web UI reads the same as one hew made. Giving an ordinary issue its first child adds the `epic` label, and it stays an epic after its last child leaves, until someone removes the label in the web UI. An operation that would mix up children and blockers is refused with an explanation instead of being recorded as something else.

### US4 — Deliver through a pull request

As an agent finishing an issue, I want `hew pr` to open a draft pull request that closes it so that work ends the same way on either forge

The draft state survives later edits to the title. If the issue still has open blockers, merging would leave it open without any error, so I am warned when the pull request is opened or amended.

### US5 — Use hewd on a Forgejo repository

As a maintainer, I want hewd to serve a Forgejo checkout so that I get the same board and pull request actions there

It picks up the same configuration and token as the command line, and labels the tracker with its host so that I know which forge I am looking at.

## Work Items

### WI1 — Recognise a configured Forgejo checkout (P1)

**Goal** Select the Forgejo backend from explicit configuration, with a repository identity that includes the host.

**Supports** US1

**Where** `tracker/detect.go`, `tracker/open.go`, `tracker/checkpoint.go`, `internal/gh/client.go`, `internal/git`, `internal/cli/config.go`, `internal/cli/exit.go`, `internal/cli/write.go`, `migrate/config.go`, `cmd/hew/main.go`

**Approach**
- Add a third backend value and a host on the repository identity. Replace checks that treat every non-local tracker as GitHub.
- Read `hew.forgejoUrl` through git and match its host against `origin`, removing any path prefix the instance is served under.
- Bind batch checkpoints to the host, owner and name on Forgejo, and leave GitHub's checkpoint key unchanged.
- Until WI2 and WI3 land, commands that need the API refuse with a clear message.

**Done when**
- With a matching `hew.forgejoUrl`, `hew config` reports the `forgejo` backend, its host and owner/name, for both SSH and HTTPS remotes, a remote with a port, and an instance under a sub-path.
- With that setting made globally, a checkout with a github.com origin still reports `github`, and one with an active local tracker still reports `local`.
- With a Forgejo origin and no setting, commands fail naming `hew.forgejoUrl`, and a test transport records no request.
- A `hew.forgejoUrl` value, or any other URL, written in files inside the repository has no effect on selection.
- An existing GitHub checkpoint resumes after the change, and a Forgejo checkpoint is refused for the same owner/name on another host.
- `hew migrate` in a Forgejo checkout refuses before reading or writing any tracker, and `--repo` still selects GitHub.

### WI2 — Authenticate and initialise a Forgejo repository (P1)

**Goal** Connect to the configured instance safely and prove it by making `hew init` work.

**Supports** US1

**Blocked by** WI1

**Where** `internal/forgejo`, `internal/git`, `internal/gh/client.go`, `tracker/open.go`, `tracker/init.go`, `internal/cli/write.go`, `internal/cli/exit.go`

**Approach**
- Add a REST client whose base URL comes only from the matched setting.
- Take the token from `FORGEJO_TOKEN`, then from `git credential fill` with prompting disabled.
- Resolve the acting login, and list and create labels, including labels an organisation shares with its repositories.
- Make the authentication error name the remedy for the backend in use.

**Done when**
- `hew init` creates the missing convention labels on a real Forgejo container, and a second run creates none.
- Authentication works on that container with `FORGEJO_TOKEN`, and separately with a token supplied only by a git credential helper.
- With neither available, or with a rejected token, the command exits 4, names both sources and does not prompt.
- The token is sent only to the configured scheme, host and port. A test shows it is not sent after a redirect to another host.
- A plain HTTP URL is refused unless its host is a loopback address.
- No error or notice contains the token or credentials embedded in a remote URL.

### WI3 — Track issues and blockers on Forgejo (P1)

**Goal** Make the everyday issue workflow behave as it does on GitHub.

**Supports** US2

**Blocked by** WI2

**Where** `internal/forgejo`, `internal/conformance`, `internal/gh/client.go`, `tracker/close.go`, `tracker/start.go`, `tracker/block.go`, `tracker/errors.go`, `internal/cli/write.go`, `.github/workflows/ci.yml`

**Approach**
- Implement the issue store: listing, reading, searching, creating, editing, labels, assignees, comments, state and blockers.
- Read dependencies for listed issues with bounded concurrency, and follow the page size the server actually returns.
- Match labels without regard to case, and create one that does not exist, as GitHub does.
- After a failed dependency edit, read the link back and succeed if it is already as asked. Never retry a write only because it returned 500.
- Check for open blockers before posting a closing comment.
- Change the conformance suite so that a backend can declare these differences, and no others: it stores no close or reopen reason; it refuses an unknown assignee; new issues reach search after a short delay; labels come back in its own order; an epic stays one after its last child leaves.
- Move the epic parts of the relationship and repeated-edit cases into cases of their own, so blockers can be tested without epics.
- Until WI4 lands, refuse operations that create or change epic links.

**Done when**
- Every conformance case that does not create an epic link passes against real Forgejo 15 and 17 containers, using only the declared differences, in a CI job that blocks merging.
- The local store and the GitHub REST client pass the changed suite without declaring any difference.
- Each declared difference is still tested: an unknown assignee is refused with the issue unchanged, and a new issue is found by search within a fixed time limit.
- `ready` omits an issue with an open blocker and includes it once the blocker closes.
- `hew block` refuses a self-block and a three-issue cycle, and adding or removing the same blocker twice succeeds both times.
- Closing a blocked issue, including as a duplicate, fails naming its open blockers and leaves its comments unchanged.
- Closing an unblocked issue as completed, not planned or duplicate states which in its comment. Reading it back reports no reason, not a guessed one.
- `start` exits 3, 5 and 6 for the same situations as on GitHub.
- An issue list longer than one server page is returned in full.
- With dependencies turned off, `ready` works with a warning, and `block` fails saying that the repository has them disabled.

### WI4 — Support epics on Forgejo (P1)

**Goal** Create, read and close epics using the encoding ADR-0002 sets.

**Supports** US3

**Blocked by** WI3

**Where** `internal/forgejo`, `internal/model`, `tracker/create.go`, `tracker/edit.go`, `tracker/block.go`, `tracker/close.go`, `tracker/plan.go`, `tracker/apply.go`

**Approach**
- Split an issue's dependencies into children or blockers by its `epic` label, and derive each listed child's parent from its epic.
- Look up the parent directly when reading one issue, so that a closed epic is still found.
- Include epic links in cycle checks.
- Validate epic rules for `apply` before its first write.

**Done when**
- The whole conformance suite passes against both containers, with no differences declared beyond those WI3 lists.
- `hew set --parent` naming an ordinary issue adds the `epic` label to it. After its last child is moved or detached, it still has the label and still reads as an epic.
- An epic made in the web UI, by adding the `epic` label and dependencies, shows its children and progress in `hew epic status`, and its children are not listed as blockers.
- `hew epic create --children` and `hew set --parent` produce links visible in Forgejo's dependency list.
- Blocking an epic, giving an issue with blockers its first child, and blocking a child on its own epic are each refused with nothing written.
- `hew apply` refuses a plan with a blocked epic before creating any issue. The same plan is still accepted on GitHub.
- An issue that two epics depend on reports the lower-numbered one as its parent, with a warning.
- `hew show` on an open issue names its parent when that epic is closed.
- Closing an epic with open children is refused, with and without `--force`, and the message says that Forgejo does not allow it.

### WI5 — Open pull requests on Forgejo (P1)

**Goal** Finish claimed work with `hew pr`, including draft state and closing links.

**Supports** US4

**Blocked by** WI3

**Where** `internal/forgejo`, `pr/pr.go`, `pr/create.go`, `pr/amend.go`, `pr/warnings.go`, `internal/cli/pr.go`, `cmd/hew/main.go`

**Approach**
- Allow the pull request workflow on any backend that has pull requests, not only GitHub.
- Represent draft state with the title prefix, and hide the prefix from title comparison and generation.
- Warn when an issue the pull request closes has open blockers.

**Done when**
- On a real container, `hew pr` opens a draft with one closing line, and merging it closes the issue.
- Amending the title of a draft leaves it a draft, and amending one marked ready leaves it ready.
- `hew pr --ready` creates a pull request that Forgejo reports as not a draft.
- Opening or amending a pull request that closes a blocked issue prints a warning naming the blockers.
- A second `hew pr` on the same branch finds the open pull request as it does on GitHub.

### WI6 — Serve Forgejo repositories in hewd (P2)

**Goal** Give a Forgejo checkout the same hewd pages and actions as a GitHub one.

**Supports** US5

**Blocked by** WI4, WI5

**Where** `daemon/server.go`, `daemon/errors.go`, `daemon/dto.go`, `daemon/cmd/hewd/main.go`, `daemon/web/src`

**Approach**
- Open the pull request workflow whenever the backend has one.
- Include the host in the tracker report and show it in the UI.
- Map the new refusals to the daemon's error kinds, then regenerate the fixtures.

**Done when**
- Started in a Forgejo checkout, hewd lists issues and epics and can open a pull request.
- The UI shows the host of a Forgejo tracker, and GitHub and local trackers look as they did before.
- Closing a blocked issue shows the blockers in the UI instead of a generic failure.
- The daemon's error responses contain no token.

### WI7 — Document Forgejo and adapt the primer (P2)

**Goal** Tell people how to set Forgejo up, and give agents accurate session instructions.

**Supports** US1, US2, US3, US4

**Blocked by** WI4, WI5

**Where** `README.md`, `DESIGN.md`, `AGENTS.md`, `docs/primer-mock.md`, `internal/conventions/primer.go`, `internal/cli/read.go`, `internal/cli/write.go`, `site`, `consumer`

**Approach**
- Document setup, token scopes, supported versions and the differences from GitHub.
- Record backend selection, credentials and the token rule in DESIGN.md, including why git config suits Forgejo when it was rejected as a marker for the local tracker.
- Replace the primer's GitHub credentials note and the instructions snippet on this backend.
- Cover the public API with a Forgejo scenario in the external consumer module.

**Done when**
- Following only the README, a person can go from a fresh Forgejo clone to a successful `hew ready`.
- The README names the token scopes that are enough for every documented command, checked against a container.
- On Forgejo, `hew prime` and the `hew init` snippet do not mention `gh` or call the tracker GitHub, and the primer stays within its token budget.
- GitHub and local primer output is unchanged.
- The consumer module opens a Forgejo tracker through an injected transport and completes a create, start and close.

## Done When

- On a real Forgejo repository, an agent using only the primer can take an issue from `hew ready` to a merged pull request, and the issue ends up closed.
- An epic planned with hew can be read and edited in Forgejo's web UI, and changes made there show in `hew epic status`.
- A cloned repository cannot cause hew to send a Forgejo token to a host the user did not configure, whatever files it contains.
- The existing GitHub and local test suites pass with their expected output unchanged.
