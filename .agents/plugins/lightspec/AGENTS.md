The lightspec spec pipeline: draft, approve, and file a feature spec as trackable work.

| Directory | What | When to read |
|-----------|------|--------------|
| `skills/draft-spec/` | Drafts a spec into `specs/NNN-slug/spec.md`, checker-enforced, or revises a Draft spec by interviewing its author | Changing the spec format, the checker, the drafting workflow, or how interview answers are folded into a spec |
| `skills/approve-spec/` | Reviews a Draft spec on substance, moves it to Accepted | Changing the review questions or the verdict vocabulary |
| `skills/spec-to-epic/` | Files an Accepted spec as a hew epic with one child per work item | Changing the mapping to hew's body conventions or the plan schema |
| `README.md` | Pipeline overview | Understanding what lightspec does |

The format lives in `skills/draft-spec/scripts/lightspec.py`, and the format is defined twice —
the skeleton generator and the checker. The tests in `tests/lightspec/draft-spec/test_lightspec.py` pin them
together; run them when changing either. That file is the source: `approve-spec` and
`spec-to-epic` run their own copies in their `scripts/` directories, kept identical by
`scripts/sync-skill-files.sh` at the repo root, so edit the draft-spec copy and re-run the sync.
`spec-to-epic` checks shape and status locally before filing, independently of other installed
skills. Its bundled `reference/example-spec.md` is also synced from draft-spec for parser tests.

Statuses are a closed vocabulary (`Draft`, `Accepted`, `Implemented`, `Superseded`) held shut by
the checker; `approve-spec` is the only thing that moves a spec off `Draft`, and it must never
run automatically after drafting — an author who approves their own work has not been reviewed.
Its substance review runs in a fresh, read-only subagent with no inherited conversation;
the calling agent gates the input and records the verdict for the unchanged spec.

`draft-spec` edits a spec but never moves its status: revising works only on `Draft`, keeps `check`
green after every write, and has no log of questions to keep because the checker holds the section
list shut — answers are folded into the body and history lives in version control. `approve-spec`
never edits what it reviews.

`spec-to-epic` gates on `Accepted` before filing: a Draft spec's issues are a quiet way of
building from something nobody signed off on. It copies explicit work item
prerequisites into native hew dependencies. Work item order breaks ties among ready issues
of the same priority.
