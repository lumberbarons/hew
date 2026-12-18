# Reference

Outcome file and branch and commit conventions for `work-issue`.

## Outcome file

What `--json <path>` writes. One object per invocation; `issues` holds one entry per issue the
run touched, which is a single entry unless `--batch` was given.

```json
{
  "skill": "work-issue",
  "status": "delivered",
  "batch": { "ceiling": 3, "delivered": 3, "remaining": 7 },
  "integration": {
    "branch": "integration/batch-42-51",
    "merged": ["fix/42-write-commands-guard-closed", "fix/47-...", "fix/51-..."],
    "gate": "go build ./... && go test ./... — passed",
    "result": "passed"
  },
  "issues": [
    {
      "number": 42,
      "type": "bug",
      "title": "Write commands guard against closed targets",
      "outcome": "delivered",
      "branch": "fix/42-write-commands-guard-closed",
      "pr": 57,
      "done_when": { "total": 3, "verified": 3 },
      "tests_added": 3,
      "tdd": "applied",
      "gate": "go build ./... && go test ./... — passed",
      "discovered": [58]
    }
  ],
  "skipped": { "claimed": 1, "untriaged": 2, "blocked": 0 }
}
```

| Field | Notes |
|---|---|
| `status` | Run-level: `delivered`, `integration_failed`, `failed`, `no_ready_work`, `not_eligible`, or `error`. Under `--batch`, `delivered` if every issue taken was delivered and Step 8 passed. |
| `reason` | **Required when `status` is not `delivered`.** The stderr message, which eligibility rule emptied the queue, or the specific pair Step 8 caught. |
| `batch` | Present only under `--batch`. `ceiling` is what sizing allowed, which may be below the requested `n`; `remaining` is the ready count left afterwards. `delivered` short of `ceiling` with `remaining: 0` is a drained queue, not a truncated run. |
| `integration` | Present only when two or more issues were delivered. `result` is `passed`, `failed`, or `conflict` — `conflict` meaning the branches would not even merge. The branch is local and unpushed; it never becomes a PR. |
| `issues` | Empty array when nothing was worked. |
| `outcome` | Per issue: `delivered` or `failed`. |
| `pr` | The PR number, or `null` on a `failed` issue — a failed issue has a pushed branch and no PR. Also `null` on a delivered issue when the tracker is local: there `branch` alone is the delivery, committed and not pushed. |
| `done_when` | Checklist items total and verified. `verified < total` on a delivered issue is a contradiction; do not emit it. |
| `tdd` | `applied`, or `not_applicable` with the reason in `gate` (config, docs, migration, wiring). |
| `skipped` | Why candidates were passed over. A run reporting `no_ready_work` with a non-zero `claimed` count is describing a stall, not a drained backlog. |

## Branch and commit conventions

Branch: `<prefix>/<n>-<slug>`, the slug being the issue title lowercased, hyphenated and
truncated. This is the **upstream** name; a local branch dedicated to the issue may keep its own
name. On a local tracker nothing is pushed and the local branch carries this name.

| Issue type | Branch prefix | Commit prefix | `hew pr` title default |
|---|---|---|---|
| `bug` | `fix/` | `fix:` | `fix: <title>` |
| `enhancement` | `feat/` | `feat:` | `feat: <title>` |
| `task` | `chore/` | `chore:` | `chore: <title>` |

`hew pr` reads the number and prefix from the upstream ref: the number to infer the issue, the
prefix to check against its type.

Commit body explains why the change is what it is, then:

```
Refs #42
```

`Refs`, not `Fixes`: the PR body `hew pr` composes carries the one `Fixes #42` that closes the
issue on merge, and a second keyword in a commit would close it even if the PR closed unmerged.
Keep `Refs` on a local tracker too; there the issue is closed by `hew close --completed` after
the merge.

Sign commits the way the repository's recent log does.
