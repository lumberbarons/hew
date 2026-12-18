# Example Output

This reference shows the expected format and level of detail for a code review report.

---

## Example Report

```
Code Review for src/order

4 files reviewed, 4 issues found (1 P1, 2 P2, 1 P3).

### 1. [P1][design] Refund authorization is decided from a client-supplied header
**Location:** src/order/auth.go:15

`RequireAdmin` reads `X-Admin` off the inbound request, and `POST /order/refund` is
gated on it. Any customer can set that header themselves, so the one endpoint that
moves money back out is unprotected. Every future check built on `RequireAdmin`
inherits the bypass.

**Fix:** Derive the role from a verified credential — a signed session token or a
server-side session lookup — returning `(Role, error)` so an authentication failure is
distinguishable from an authenticated non-admin. Read the role from request context
populated by authentication middleware, never from a header.

**Done when:** No function derives a role or permission from `r.Header.Get`, and a
request carrying only `X-Admin: true` receives 403 from `POST /order/refund`.

### 2. [P2][design] Discount rules are inlined in the HTTP handler
**Location:** src/order/handler.go:23

`handleCheckout` parses the request and then computes volume discounts inline, even
though `pricing.go` already owns that ladder. Adding a second entry point — the queue
consumer planned for bulk imports, or a CLI — means re-implementing the tiers, and the
two copies drift silently: the quote endpoint and the checkout endpoint would show
different totals with no error anywhere.

**Fix:** Call `pricing.LineTotalCents(unitCents, qty)` from the handler and delete the
inline tier ladder at handler.go:23-31.

**Done when:** `handler.go` contains no discount arithmetic, and both the checkout and
quote paths reach their totals through `pricing.go`.

### 3. [P2][correctness] Quote cache is keyed on customer alone
**Location:** src/order/quote.go:34

`quoteCache` is keyed on `customerID`, but `Quote` also depends on `currency`. A
customer who asks for a quote in USD and then in EUR gets the USD figure back for as
long as the entry lives, because the second call finds a hit at quote.go:36 and returns
before the currency is consulted. The checkout total, computed uncached, then disagrees
with the quote the customer was shown.

**Fix:** Key the cache on a `quoteKey{customerID string; currency Currency}` struct and
build it in one place, `keyFor(customerID, currency)`.

**Done when:** `quoteCache` is indexed by `quoteKey`, and a test that quotes one customer
in USD and then EUR receives two different totals.

### 4. [P3][design] `processOrder` does not distinguish itself from its sibling handlers
**Location:** src/order/handler.go:61

`Routes` registers `processOrder`, `refund` and `quote`. Two name the operation; the
first names nothing, so the doc comment has to supply what the name omits. A maintainer
scanning `Routes` for the order-placement endpoint has to read the body to be sure.

**Fix:** Rename to `handleCheckout`, matching the operation it serves, and update the
registration in `Routes`.

**Done when:** `processOrder` no longer appears in `handler.go` and `POST /checkout`
dispatches to `h.handleCheckout`.
```

---

## Format Rules

- Each finding is an H3 header with its priority and lens tag (`[design]` or `[correctness]`),
  then **Location:**, the explanation, **Fix:** and **Done when:**, as in the example. A merged
  finding carries the tag of the lens whose explanation survived.
- Start with `N files reviewed, M issues found (severity breakdown).` The count is the *reported*
  findings; list no passing items and no tables.
- On code that holds up, the verdict SKILL.md asks for replaces the findings:

  ```
  Code Review for pricing/

  4 files reviewed, 0 issues found.

  The design holds up and no failing trace turned up. Rates are injected through a protocol
  rather than fetched, so the conversion logic is testable without a network; each module has
  one job; and the error hierarchy gives callers a single type to branch on with the offending
  value attached. Nothing here rises to a finding.
  ```

- When the cap in SKILL.md cuts findings, end with the footer it gives, for example
  `Note: 7 additional findings omitted (4 P2, 3 P3) — re-run after addressing these to surface what remains.`

---

## Pattern slugs

Take a findings file's `pattern` (see [FINDINGS.md](FINDINGS.md)) from this list, so the same
root cause keeps the same slug between runs. Use `other-<slug>` when nothing fits; a recurring
`other-` slug means this list needs extending.

```
api-design
boundary-condition
concurrency-hazard
dead-code
duplicated-logic
error-handling-strategy
leaky-abstraction
logic-error
resource-handling
single-responsibility
unclear-naming
unsafe-state-transition
untestable-seam
```

A merged finding takes its slug from the root cause, not from the lens tag or the phrasing
retained.
