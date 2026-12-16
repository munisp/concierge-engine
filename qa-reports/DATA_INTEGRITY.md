# Data integrity

Read-only SQL on the dev database (postgres-0, db `concierge`), 16 Dec 2026, after the audit runs. 9,488 confirmed bookings, mostly seeded hotel load-test data.

| # | Check | Result |
|---|---|---|
| 1 | Duplicate idempotency keys on requests | 0 ✓ |
| 2 | Booking in a different business from its request | 0 ✓ |
| 3 | Assignment in a different business from its booking | 0 ✓ |
| 4 | Chauffeur or car from another business on an assignment | 0 ✓ |
| 5 | More than one active assignment per booking | 0 ✓ |
| 6 | More than one booking per request | 7 requests, but every extra one is marked DUPLICATE (19 rows): the simultaneous-confirm guard worked and recorded the losers ✓ |
| 7 | CONFIRMED request without booking | 0 ✓ |
| 8 | Payment amount ≠ quote total/deposit | 0 ✓ |
| 9 | Payment currency ≠ quote currency | 0 ✓ |
| 10 | Review filed under the wrong client | 0 ✓ |
| 11 | Duplicate review on one trip | 0 ✓ (unique key) |
| 12 | Direct CONFIRMED bookings with no captured payment | **31 (Demo Lagos)**: see BUG-02 |
| 13 | Captured payment with no booking | 1 (Film Rehearsal, 13 Dec, NGN 45,000 sandbox; request still AWAITING_PAYMENT): **suspected** payment-to-booking gap |
| 14 | Requests stuck in CAPTURING | 12, no quote, oldest 12 Dec (BUG-14) |
| 15 | Requests AWAITING_PAYMENT | 44; website requests nobody sees (BUG-01) |
| 16 | `payment_intents.booking_id` | Never set (0 of 102); payments link to bookings only through the quote. Works, but the column is dead. |

## Persistence checks in the browser
- The assignment is still on the dispatch board after a reload (W-02).
- The review is remembered after a reload (W-04).
- The hotel ride appears for both the desk and staff (W-06).

## Test data left by this audit (Film Rehearsal only)
QA Guest / QA Double / QA Booker / QA Desk Guest / QA Unpaid / QA XSS 12161526: requests, one completed trip with review, one hotel ride, one unpaid-confirmed booking. Plus three `tenant.autonomy_changed` audit rows on Marina Crest (value unchanged at 0).
