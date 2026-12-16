# User journeys tested

All in a real Chromium browser through the UI, unless marked API. Writes were made in **Film Rehearsal (dry runs)** only, except the S-04 write probe on Marina Crest (it re-saved the value already stored).

| # | Journey | Roles | Result | Evidence |
|---|---|---|---|---|
| J1 | Guest books on a business website | guest → staff | **Partial.** Booking stored with a reference; staff cannot find it in any queue (BUG-01) | P-05, W-08 |
| J2 | Staff books for a caller and takes payment | platform admin @ Film Rehearsal | Pass: quote NGN 110.00, sandbox payment, "confirmed and waiting" | W-01, shots/W-01-* |
| J3 | Dispatcher assigns car + chauffeur, sends links | staff | Pass; the assignment is still there after reload | W-02 |
| J4 | Chauffeur runs the trip | chauffeur (signed link, phone size) | Pass: En route → Arrived → On board → Start → Complete | W-03 |
| J5 | Guest follows the car | guest (tracking link) | Pass: "On the way to you", "Arrived at pickup", "You're on board", "Journey in progress", "Journey complete" | W-03 |
| J6 | Guest reviews the trip | guest | Pass: saved, remembered after reload, a second one not stored | W-04 |
| J7 | Staff sees the client's history | staff | Pass: client 360 shows the client and spend | W-05 |
| J8 | Hotel desk books a car on account | partner (rehearsal.miradouro) | Pass: booked, under Rides, monthly statement shown, no agency rides visible | W-06 |
| J9 | Staff sees the hotel's ride | staff | Pass: on the dispatch board, confirmed without payment | W-06 |
| J10 | LiveryOS ops signs in and works the ride lists | liveryos.ops | Pass | L-02, L-03 |
| J11 | Sign out | staff, LiveryOS | Pass (old API token still valid until expiry, BUG-08) | S-11, L-05 |
| J12 | Self sign-up | new visitor | **Blocked by design:** registration disabled in Keycloak and Frappe | P-02, L-01 |

The full ride (J2→J7) was earlier filmed end to end in the v7 demo film, with the same results.
