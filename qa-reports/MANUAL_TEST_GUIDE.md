# Manual test guide: Concierge Engine + LiveryOS (dev)

Versions: core dev-c45, web dev-c28 (16 Dec 2026). Do every write in **Film Rehearsal (dry runs)**. Logins are in `~/.concierge-dev-login` and `~/.liveryos-dev-login`. Use a private window for each role so sessions don't mix. Pick a date at least 3 weeks ahead and an odd time (e.g. 07:20) so you don't collide with film rehearsals.

## 1. Guest books on the website → staff take it from there (BUG-01, BUG-04, BUG-09)
1. Open https://concierge.newfire.app/site/marina-crest/ → **Book now**.
2. Fill in the name "Test <your initials> <time>", a **new** phone number, pickup, drop-off, date and time. **Wait at least 3 seconds**, then **Send my request**.
   - ✓ A "received" page with a reference and a price.
3. Press Back and send the same form again.
   - ✓ Same reference: one request, not two.
4. Sign in at https://concierge.newfire.app as platform.admin and pick **Film Rehearsal** in the business switcher (top right). (The site slug `marina-crest` is Film Rehearsal's site.)
5. **Dispatch board** → the **Waiting for payment** card at the top.
   - ✓ Your guest is listed, From "Website", with the price.
6. Press **Payment link**.
   - ✓ "Payment link (copied): https://pay.concierge.engine/p/…".
7. Press **Record test payment**.
   - ✓ The row leaves Waiting for payment and appears under **Bookings to dispatch**.
8. Shared phone: send the form again with the **same phone** as step 2 but a different name (e.g. "Someone Else").
   - ✓ On Waiting for payment, the new row has its own name and a ⚠ "same phone/e-mail as Test …" warning. It is not filed under your first guest.

## 2. Requests with no price yet (BUG-14)
1. On **Waiting for payment**, find a row with no price (state "Capturing").
   - ✓ It has **Get price** and **Close**.
2. Press **Close** → **Yes, close it** on one of your own test rows only.
   - ✓ The row disappears.

## 3. Staff booking and payment
1. **New booking**. Fill in name, phone, pickup "Lisbon Airport, Terminal 1", destination, time, and the service "Lisbon Airport Transfer".
2. **Get instant quote**.
   - ✓ "Your quote" with a total.
3. **Confirm & pay** → **Pay now (test payment)**.
   - ✓ "…is confirmed and waiting".

## 4. Dispatch
1. **Dispatch board** → find your guest's row → choose **Car** (Mercedes S-Class) and **Chauffeur** (Chinedu Obi). The lists can take a few seconds to fill.
2. Press **Assign**.
   - ✓ An assignment card appears.
3. Press **Chauffeur link**, then **Client link**. Copy both links from the card.
4. Reload the page.
   - ✓ The assignment is still there.

## 5. Chauffeur and guest, side by side (BUG-13)
1. Open the chauffeur link on your phone (or a narrow window). Allow location.
2. Open the client link in another window.
3. On the chauffeur page, press each button in turn: **En route to pickup**, **Arrived**, **Passenger on board**, **Start trip**, **Complete trip**. After each one, reload the guest page.
   - ✓ The guest page shows in turn: "On the way to you", "Arrived at pickup", "You're on board", "Journey in progress", "Journey complete".
   - ✓ The map loads its tiles (the new security policy allows them).
4. On the guest page: tap 5 ★, write a sentence, **Submit review**, then reload.
   - ✓ "Thank you — your review is already on file".

## 6. Hotel partner desk
1. New private window: https://concierge.newfire.app/partner → sign in as rehearsal.miradouro.
2. **Book a car**: guest name, room, phone, drop-off, date and time, passengers, service → **Book the car**.
   - ✓ "Booked: … Confirmed".
3. **Rides** tab.
   - ✓ Your ride is listed, and none of the agency's guests appear.
4. **Monthly** tab.
   - ✓ The statement view is shown.
5. Back in the staff window, **Dispatch board**.
   - ✓ The hotel ride is there, confirmed with no payment step.

## 7. Roles (Marina Crest logins: look only, change nothing) (BUG-03, BUG-05, BUG-11)
1. Sign in as marina.viewer. Open **Settings**, **Studio**, **Dispatch board**.
   - ✓ "Your role can view but not change anything here." Save / New / Add / Generate are greyed out.
2. As marina.viewer, **Clients** → a client → **360**.
   - ✓ No export button: "The business owner can export this client's data."
3. Sign in as marina.dispatcher → **Admin** (AI autonomy).
   - ✓ Save is disabled: "Only the business owner can change the AI autonomy dial."
4. Sign in as marina.owner → **Admin**.
   - ✓ Save is enabled. Don't change the value.
5. Sign in as lagos.owner.
   - ✓ You see only Demo Lagos data. There is no business switcher.

## 8. Concierge desk wording (BUG-12)
1. As platform.admin (Film Rehearsal), **Concierge desk** → open a held reply.
   - ✓ The reason is a plain sentence, e.g. 'The AI mentioned "2027" but couldn't check it against the booking system.' The raw text is under **Technical detail**.

## 9. Sign-in and sign-out (BUG-08, BUG-10)
1. At the sign-in page, enter marina.viewer with a wrong password, **once only**. Brute-force lockout is on.
   - ✓ "Invalid username or password".
   - ✗ No "Forgot password" link until you run `keycloak/setup.sh` (see BUG_REPORT, BUG-08/10).
2. Sign in properly, press **Sign out**, then press Back and open /dispatch.
   - ✓ It asks you to sign in again.

## 10. LiveryOS
1. https://liveryos.newfire.app/login → **Login with Keycloak** → liveryos.ops.
2. Open Livery Ride, Driver, Vehicle, Sales Order, Sales Invoice and Customer.
   - ✓ Each list loads.
3. /app/user and /app/role open. This is expected: liveryos.ops is the admin login (BUG-06, by design).
4. Sign out, then open /app/livery-ride.
   - ✓ You are sent back to sign-in.

## 11. Public sites on a phone (BUG-07, BUG-18)
Open each site on a phone: /site/demo-lagos/, /site/marina-crest/, /site/marina-crest-chauffeurs/, /site/tejo-luxe/.
- ✓ No sideways scrolling, and every link works.
- ✓ The footer has **Privacy** and **Contact**. Privacy explains what the form collects. Contact shows WhatsApp and a **Request a booking** button.
Then open the console on the phone: **Leads** and **Campaigns**.
- ✓ No sideways page scrolling. Wide tables scroll inside their card.

## Re-run the automated version
```
cd ~/Documents/concierge-engine
export QA_RUN=$(date +%m%d%H%M) NODE_PATH=~/Documents/ProspectFlow/node_modules
~/Documents/ProspectFlow/node_modules/.bin/playwright test -c tests/e2e-audit
```
Run 01-public before 03-workflows: W-08 looks for the website guest that 01 submits.
