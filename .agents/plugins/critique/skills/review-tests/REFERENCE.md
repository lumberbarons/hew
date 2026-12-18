# Example Output

This reference shows the expected format and level of detail for a tests review report.

---

## Example Report

```
---
Tests Review for tests/order

3 files reviewed, 4 issues found (1 P1, 2 P2, 1 P3).
Method: static read, no coverage tool run; mutation check confirmed 3 findings and dropped 1; tests/order/testdata/ skipped as fixtures.

### 1. [P1] Shared mutable state between test cases
**Location:** tests/order/service_test.go:34

A package-level `testDB` variable is opened in TestMain and reused across all tests without resetting state. TestCancelOrder passes alone but fails after TestPlaceOrder, which leaves an order row that CancelOrder's "no open orders" assertion counts.

**Fix:** Replace the package-level `testDB` with a per-test database built in a `newTestDB(t)` helper that registers its teardown with `t.Cleanup`.

**Done when:** service_test.go has no package-level mutable state, and `go test -run 'TestPlaceOrder|TestCancelOrder' ./tests/order` passes in either order.

### 2. [P2] Assertion checks error only, ignores result
**Location:** tests/order/service_test.go:78

TestPlaceOrder calls PlaceOrder and asserts `err == nil` but never inspects the returned order. The test claims to verify order placement, but if PlaceOrder were changed to `return Order{}, nil`, this test would still incorrectly pass — the central contract is unverified. Confirmed by mutation: `return Order{}, nil`.

**Fix:** Assert on the returned order's ID, total and status against the values the request implies.

**Done when:** TestPlaceOrder compares the returned order's ID, total and status with expected values, and fails when PlaceOrder returns a zero-value Order.

### 3. [P2] Test name doesn't communicate intent
**Location:** tests/order/handler_test.go:12

"TestHandler" gives no indication of what scenario is being verified. When this test fails in CI, the developer must read the test body to understand what broke.

**Fix:** Rename to TestCheckout_AppliesVolumeDiscount.

**Done when:** No test in handler_test.go is named TestHandler, and the renamed test's name states the scenario it asserts.

### 4. [P3] Missing edge case for duplicate order
**Location:** tests/order/repo_test.go:55

Only the happy path (create new order) is tested. If Create stopped rejecting an existing ID, nothing would fail.

**Fix:** Add a case that creates an order, creates a second with the same ID, and asserts `ErrConflict`.

**Done when:** repo_test.go has a test that inserts a duplicate order ID and asserts `errors.Is(err, ErrConflict)`.
---
```

---

## Format Rules

- Each finding is an H3 header with its priority, then **Location:**, the explanation, **Fix:**
  and **Done when:**, as in the example.
- Start with `N files reviewed, M issues found (severity breakdown).` The count is the *reported*
  findings; list no passing items and no tables.
- One `Method:` line follows, on every report including a clean one: how the tests were read
  (static, or a named coverage tool's output); the mutation check's outcome — confirmed, dropped,
  and unchecked with the reason ("2 unchecked: need a database"); and in-scope paths not reviewed
  as tests, summarised by directory. A dropped finding appears only as a count there.
- When the cap in SKILL.md → "Collapse patterns, then cap at ten" cuts findings, end with the
  footer it gives, for example
  `Note: 7 additional findings omitted (4 P2, 3 P3) — re-run after addressing these to surface what remains.`

---

## Pattern slugs

Take a findings file's `pattern` (see [FINDINGS.md](FINDINGS.md)) from this list, so the same
root cause keeps the same slug between runs. Use `other-<slug>` when nothing fits; a recurring
`other-` slug means this list needs extending.

```
dead-expectation
isolation-hazard
loose-matching
missing-coverage
missing-edge-case
permanently-skipped-test
reimplemented-logic
shared-mutable-state
tautological-assertion
unclear-test-name
```
