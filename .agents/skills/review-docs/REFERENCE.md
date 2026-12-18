# Example Output

This reference shows the expected format and level of detail for a documentation review report.

---

## Example Report

```
---
Documentation Review for .

9 files reviewed, 7 issues found (1 P1, 2 P2, 3 P3, 1 P4).

### 1. [P1] Quick start seed command is destructive
**Location:** README.md:45

The quick start instructs users to run `make seed`, which drops all tables before recreating them. A new contributor following these steps on a shared dev database would destroy existing test data.

**Fix:** Point the quick start at `make seed-safe`, which inserts only missing rows, and move `make seed` to a "Resetting your database" section that warns it drops every table.

**Done when:** The quick start at README.md:45 runs no command that drops tables, and every mention of `make seed` sits beside a warning that it destroys existing data.

### 2. [P2] API example references deleted endpoint
**Location:** docs/api.md:23

The curl example calls `POST /v1/users`, which was removed in the v2 migration. Running the example as-is returns a 404.

**Fix:** Change the example to `POST /v2/users` and add the `Authorization: Bearer <token>` header v2 requires.

**Done when:** The curl example at docs/api.md:23 targets `/v2/users` and sends an `Authorization: Bearer` header.

### 3. [P2] Broken import target in root CLAUDE.md
**Location:** CLAUDE.md:14

The import `@docs/setup-guide.md` points to a file that was renamed to `docs/getting-started.md`. Any tool resolving this import gets nothing, and the setup instructions silently drop out of every session.

**Fix:** Change the import to `@docs/getting-started.md`.

**Done when:** CLAUDE.md:14 imports `@docs/getting-started.md`, and the validator reports no broken import in CLAUDE.md.

### 4. [P3] Stale setup command in AGENTS.md
**Location:** AGENTS.md:22

The setup section tells contributors to run `make bootstrap`, which was replaced by `make setup` when the Makefile was reorganized for v2. Anyone — human or agent — following it stops at the first step with "no rule to make target 'bootstrap'".

**Fix:** Replace `make bootstrap` with `make setup` and list the Go toolchain prerequisite beside it.

**Done when:** AGENTS.md names `make setup`, no doc mentions `make bootstrap`, and the setup section states the required Go version.

### 5. [P3] No expected output after main setup step
**Location:** README.md:12

After `docker compose up`, the reader has no way to tell success from a silent failure.

**Fix:** Add a "You should see:" block with the startup log lines that mark a healthy stack.

**Done when:** README.md shows the expected log output directly after the `docker compose up` step.

### 6. [P3] Personal sandbox URL in shared CLAUDE.md
**Location:** CLAUDE.md:31

The line `API_BASE=http://localhost:3001` is a developer-specific sandbox URL. Other contributors use a different port or a remote endpoint, so every agent session is told the wrong base URL.

**Fix:** Move the line to `CLAUDE.local.md`, or replace it with `http://localhost:<port>` and say where the port is configured.

**Done when:** The shared CLAUDE.md contains no hardcoded `localhost:3001`.

### 7. [P4] Inconsistent terminology for setup section
**Location:** frontend/README.md:8

The frontend README uses "Installation" in its heading but the root README links to it as "Setup".

**Fix:** Rename the heading to "Setup".

**Done when:** frontend/README.md:8 reads "Setup", matching the root README's link text.
---
```

---

## Format Rules

- Each finding is an H3 header with its priority, then **Location:**, the explanation, **Fix:**
  and **Done when:**, as in the example. Order findings by severity.
- Start with `N files reviewed, M issues found (severity breakdown).` The count is the *reported*
  findings; list no passing items and no tables.
- When the cap in SKILL.md cuts findings, end with the footer it gives, for example
  `Note: 4 additional findings omitted (1 P2, 2 P3, 1 P4) — re-run after addressing these to surface what remains.`

---

## Pattern slugs

Take a findings file's `pattern` (see [FINDINGS.md](FINDINGS.md)) from this list, so the same
root cause keeps the same slug between runs. Use `other-<slug>` when nothing fits; a recurring
`other-` slug means this list needs extending.

```
broken-reference
derivable-content
drifted-enumeration
failing-quickstart
hardcoded-local-path
missing-expected-output
missing-prerequisite
oversized-claude-md
stale-command
```
