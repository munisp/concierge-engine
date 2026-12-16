// Phase 8 + 10: whole business processes through the UI, across roles, in Film Rehearsal.
//  W-01..05  staff booking -> sandbox payment -> dispatch -> chauffeur -> guest tracking -> completion -> review
//  W-06..07  hotel partner desk books a car -> staff dispatch sees it confirmed -> monthly statement line
//  W-08      where does a website request show up for staff?
const { test, expect, request: pwRequest } = require('@playwright/test');
const { CE, REHEARSAL, RUN, observe, shot, watch, ceLogin, bearerOf } = require('./helpers');

test.describe.configure({ mode: 'serial' });
const S = {};
const GUEST = `QA Booker ${RUN}`, PHONE = '+35194' + RUN.slice(-7).padStart(7, '0');
const DESK_GUEST = `QA Desk Guest ${RUN}`;
const SERVICE = 'Lisbon Airport Transfer', DRIVER = 'Chinedu Obi', CAR = 'Mercedes S-Class';
// A pick-up far enough ahead, and on its own 2-hour slot, so it never collides with film rehearsals.
const dayAhead = 20 + (parseInt(RUN.slice(-4), 10) % 40);
const slotHour = 6 + 2 * (parseInt(RUN.slice(-2), 10) % 7);
const isoDay = (d) => new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Lisbon' }).format(new Date(Date.now() + d * 86400000));
const hh = (h) => String(h).padStart(2, '0');

let staff; // platform admin, inside Film Rehearsal
test.beforeAll(async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  staff = await ctx.newPage(); staff.w = watch(staff);
  await ceLogin(staff, 'platform.admin', { tenant: REHEARSAL });
  S.auth = await bearerOf(staff);
});
const nav = async (label) => { await staff.locator('.side-nav a', { hasText: label }).first().click(); await staff.waitForLoadState('networkidle').catch(() => {}); await staff.waitForTimeout(1500); };
const see = (text, timeout = 30000) => staff.locator('.page').getByText(text, { exact: false }).first().waitFor({ timeout });

test('W-01 staff books a ride, gets an instant quote and records a sandbox payment', async () => {
  await nav('New booking');
  const inputs = staff.locator('.page .card input');
  await inputs.nth(0).fill(GUEST); await inputs.nth(1).fill(PHONE);
  await inputs.nth(2).fill('Lisbon Airport, Terminal 1'); await inputs.nth(3).fill('Pestana Palace, Lisbon');
  await staff.locator('.page input[type="datetime-local"]').first().fill(`${isoDay(dayAhead)}T${hh(slotHour)}:00`);
  const sel = staff.locator('.page .card select').nth(1);
  const opt = (await sel.locator('option').allInnerTexts()).find((o) => o.includes(SERVICE));
  await sel.selectOption({ label: opt });
  await staff.locator('.page button', { hasText: 'Get instant quote' }).click();
  await see('Your quote', 60000);
  const quote = (await staff.locator('.page').innerText()).match(/Total[^\n]*\n?[^\n]*/)?.[0];
  await shot(staff, 'W-01-quote');
  await staff.locator('.page button', { hasText: 'Confirm & pay' }).click();
  await see('Complete payment');
  await staff.locator('.page button', { hasText: 'Pay now (test payment)' }).click();
  await see('is confirmed and waiting');
  await shot(staff, 'W-01-confirmed');
  observe('workflow', 'pass', 'Staff booking: quote, sandbox payment, confirmed', { guest: GUEST, quote, when: `${isoDay(dayAhead)} ${hh(slotHour)}:00 Lisbon` });
});

test('W-02 dispatch: the paid booking waits on the board; assign chauffeur and car; chauffeur link', async () => {
  await nav('Dispatch board');
  const row = staff.locator('.page tr', { hasText: GUEST }).filter({ has: staff.getByRole('button', { name: 'Assign' }) }).first();
  await row.waitFor({ timeout: 60000 });
  const pick = async (label, text) => {
    const s = row.getByLabel(label);
    for (let i = 0; i < 30 && !(await s.locator('option').allInnerTexts()).some((o) => o.includes(text)); i++) await staff.waitForTimeout(1000);
    const o = (await s.locator('option').allInnerTexts()).find((x) => x.includes(text));
    await s.selectOption({ label: o });
  };
  await pick('Car', CAR); await pick('Chauffeur', DRIVER);
  await row.getByRole('button', { name: 'Assign' }).click();
  const card = staff.locator('.page .card', { has: staff.locator('strong', { hasText: GUEST }) }).filter({ has: staff.getByRole('button', { name: 'Chauffeur link' }) }).first();
  await card.waitFor({ timeout: 60000 });
  await card.getByRole('button', { name: 'Chauffeur link' }).click();
  const linkText = await card.getByText('Chauffeur link (copied)').innerText({ timeout: 30000 });
  S.chauffeurURL = linkText.match(/https:\/\/\S+/)[0];
  S.assignmentToken = S.chauffeurURL.split('token=')[1];
  await shot(staff, 'W-02-assigned');
  observe('workflow', 'pass', 'Dispatch: assigned chauffeur + car, chauffeur link issued', {});
  // Persistence: after a reload the assignment is still there.
  await staff.reload(); await staff.waitForTimeout(3000);
  const still = await staff.locator('.page .card', { has: staff.locator('strong', { hasText: GUEST }) }).first().isVisible();
  observe('persistence', still ? 'pass' : 'bug', 'Assignment still on the board after reload', {});
  expect(still).toBeTruthy();
});

test('W-03 chauffeur drives the trip; the guest follows it on the tracking page', async ({ browser }) => {
  // Staff mint the guest's tracking link from the same dispatch card ("Client link").
  const card = staff.locator('.page .card', { has: staff.locator('strong', { hasText: GUEST }) }).filter({ has: staff.getByRole('button', { name: 'Client link' }) }).first();
  await card.getByRole('button', { name: 'Client link' }).click();
  S.trackURL = (await card.getByText('Tracking link (copied)').innerText({ timeout: 30000 })).match(/https:\/\/\S+/)[0];
  const ctxD = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  await ctxD.grantPermissions(['geolocation'], { origin: CE }); await ctxD.setGeolocation({ latitude: 38.7262, longitude: -9.1512, accuracy: 12 });
  const drv = await ctxD.newPage(); const dw = watch(drv);
  await drv.goto(S.chauffeurURL); await drv.getByText('Status').first().waitFor({ timeout: 60000 });
  const guestShown = (await drv.innerText('body')).includes(GUEST);
  await shot(drv, 'W-03-chauffeur-start');
  const ctxG = await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true });
  const gst = await ctxG.newPage(); const gw = watch(gst);
  await gst.goto(S.trackURL); await gst.waitForLoadState('networkidle').catch(() => {});
  const seen = [];
  for (const label of ['En route to pickup', 'Arrived', 'Passenger on board', 'Start trip', 'Complete trip']) {
    const b = drv.getByRole('button', { name: label, exact: true });
    if (!(await b.count())) { seen.push(`(no "${label}" button; offered: ${(await drv.locator('.row button').allInnerTexts()).join('|')})`); continue; }
    await b.click(); await drv.waitForTimeout(2500);
    const st = (await drv.locator('dd strong').last().innerText().catch(() => '?')).trim();
    await gst.reload(); await gst.waitForTimeout(3000);
    const g = (await gst.locator('.card h2').allInnerTexts().catch(() => [])).slice(0, 2).join(' / ');
    seen.push(`${label} -> chauffeur ${st} -> guest "${g}"`);
  }
  await shot(drv, 'W-03-chauffeur-done'); await shot(gst, 'W-03-guest-done');
  const ok = seen.some((x) => /COMPLETED_TRIP|COMPLETED/.test(x));
  observe('workflow', ok ? 'pass' : 'bug', 'Chauffeur status steps and what the guest sees', { seen, guestNameOnChauffeurPage: guestShown, chauffeurErrors: dw.pageErrors, chauffeurFailed: dw.failed, guestErrors: gw.pageErrors });
  S.gst = gst;
  expect(ok).toBeTruthy();
});

test('W-04 after the ride the guest leaves a review, and it is saved', async () => {
  const gst = S.gst;
  await gst.reload(); await gst.waitForTimeout(2500);
  const form = gst.locator('#review');
  if (!(await form.count())) { observe('workflow', 'finding', 'No review form on the tracking page after completion', {}); await shot(gst, 'W-04-no-review'); return; }
  await form.getByRole('button', { name: '★' }).nth(4).click();
  await form.locator('textarea').fill(`QA audit review ${RUN}`);
  await form.getByRole('button', { name: 'Submit review' }).click();
  await gst.waitForTimeout(2500);
  await gst.reload(); await gst.waitForTimeout(3000);
  const saved = (await gst.innerText('body')).includes('your review is already on file');
  await shot(gst, 'W-04-review');
  observe('workflow', saved ? 'pass' : 'bug', 'Guest review saved and remembered after reload', {});
  // Second submit through the API with the same token must not create a second review.
  const tok = new URL(S.trackURL).searchParams.get('token');
  const rq = await pwRequest.newContext();
  const r = await rq.post(CE + `/v1/track/${tok}/review`, { data: { rating: 1, text: 'dup', publish_consent: true } });
  observe('data', 'info', 'A second review on the same trip (API, same token)', { httpStatus: r.status(), note: 'check reviews table: unique (tenant_id, assignment_id) ON CONFLICT DO NOTHING' });
  expect(saved).toBeTruthy();
});

test('W-05 the trip appears in the client\'s 360 view, with the right status', async () => {
  await nav('Clients');
  await staff.getByPlaceholder(/name, email or phone/i).fill(GUEST);
  await staff.getByRole('button', { name: 'Search' }).click();
  await staff.locator('.page tr', { hasText: GUEST }).first().getByText('360').click();
  await staff.waitForTimeout(3500);
  const text = await staff.locator('.page').innerText();
  await shot(staff, 'W-05-client360');
  const hasReq = /Requests \(\d+\)/.test(text), completed = /COMPLETED|Completed/.test(text);
  observe('workflow', hasReq ? 'pass' : 'bug', 'Client 360 lists the request', { hasReq, completedShown: completed, excerpt: text.replace(/\s+/g, ' ').slice(0, 300) });
  expect(hasReq).toBeTruthy();
});

test('W-06 hotel partner desk books a car; staff see it confirmed without payment', async ({ browser }) => {
  const ctx = await browser.newContext(); const hot = await ctx.newPage(); const hw = watch(hot);
  await ceLogin(hot, 'rehearsal.miradouro');
  await hot.getByRole('tab', { name: 'Book a car' }).waitFor({ timeout: 60000 });
  await shot(hot, 'W-06-desk-home');
  const f = (n) => hot.locator(`.desk-form [name="${n}"]`);
  await f('guest_name').fill(DESK_GUEST); await f('room').fill('412'); await f('guest_phone').fill('+33698' + RUN.slice(-6));
  await f('dropoff').fill('Lisbon Airport, Terminal 1');
  await f('date').fill(isoDay(dayAhead + 1)); await f('time').fill(`${hh(slotHour)}:30`);
  await f('passengers').fill('2');
  const so = (await f('service_id').locator('option').allInnerTexts()).find((o) => o.includes(SERVICE));
  await f('service_id').selectOption({ label: so });
  await hot.getByRole('button', { name: 'Book the car' }).click();
  const done = await hot.locator('.desk-done').waitFor({ timeout: 30000 }).then(() => true, () => false);
  const doneText = done ? (await hot.locator('.desk-done').innerText()).replace(/\s+/g, ' ') : (await hot.innerText('body')).slice(0, 300);
  await shot(hot, 'W-06-desk-booked');
  observe('workflow', done ? 'pass' : 'bug', 'Hotel desk booking', { doneText: doneText.slice(0, 200), errors: hw.pageErrors });
  // Rides tab lists it.
  await hot.getByRole('tab', { name: /Rides/ }).click(); await hot.waitForTimeout(2500);
  const listed = await hot.locator('.desk-rides tr', { hasText: DESK_GUEST }).count();
  observe('workflow', listed ? 'pass' : 'bug', 'Hotel desk Rides lists the new ride', { listed });
  // Monthly tab.
  const monthly = hot.getByRole('tab', { name: /Monthly/ });
  if (await monthly.count()) { await monthly.click(); await hot.waitForTimeout(2000); await shot(hot, 'W-07-desk-monthly'); }
  const mText = (await hot.innerText('body')).replace(/\s+/g, ' ');
  observe('workflow', /statement|month/i.test(mText) ? 'pass' : 'finding', 'Hotel desk monthly statement view', { excerpt: mText.slice(0, 260) });
  // Isolation: the desk shows no rides from other partners (agency guests).
  const agencyLeak = await hot.locator('.desk-rides tr', { hasText: /Marco Rossi/ }).count();
  observe('security', agencyLeak ? 'bug' : 'pass', 'Hotel desk does not show the agency\'s rides', { agencyLeak });
  await ctx.close();
  // Staff side: on the dispatch board, confirmed (bill to desk), no payment step.
  await nav('Dispatch board');
  const onBoard = await staff.locator('.page tr', { hasText: DESK_GUEST }).first().waitFor({ timeout: 60000 }).then(() => true, () => false);
  await shot(staff, 'W-06-staff-dispatch');
  observe('cross-role', onBoard ? 'pass' : 'bug', 'Partner desk ride appears on staff dispatch board', { onBoard });
  expect(done && onBoard).toBeTruthy();
});

test('W-08 where staff find a website booking request', async () => {
  const name = `QA Guest ${RUN}`;
  const places = {};
  for (const [label, path] of [['Dispatch board', '/dispatch'], ['Concierge desk', '/console'], ['Leads', '/leads'], ['Cases', '/cases']]) {
    await staff.goto(CE + path); await staff.waitForLoadState('networkidle').catch(() => {}); await staff.waitForTimeout(2500);
    places[label] = await staff.locator('.page').getByText(name).count();
  }
  observe('workflow', Object.values(places).some((n) => n) ? 'pass' : 'bug', 'A website booking request is visible in a staff work queue', { places, note: 'request state AWAITING_PAYMENT' });
});

test('W-09 business rule: can a booking be confirmed without payment?', async () => {
  // The console always routes a direct booking through payment. The API also exposes POST /v1/quotes/{id}/confirm,
  // which no screen calls. Does it confirm an unpaid quote? (Film Rehearsal only.)
  const name = `QA Unpaid ${RUN}`;
  await nav('New booking');
  const inputs = staff.locator('.page .card input');
  await inputs.nth(0).fill(name); await inputs.nth(1).fill('+35193' + RUN.slice(-7));
  await inputs.nth(2).fill('Lisbon Airport, Terminal 1'); await inputs.nth(3).fill('Hotel Avenida Palace, Lisbon');
  await staff.locator('.page input[type="datetime-local"]').first().fill(`${isoDay(dayAhead + 2)}T${hh(slotHour)}:00`);
  const sel = staff.locator('.page .card select').nth(1);
  await sel.selectOption({ label: (await sel.locator('option').allInnerTexts()).find((o) => o.includes(SERVICE)) });
  const qResp = staff.waitForResponse((r) => r.request().method() === 'POST' && /\/v1\/.*quote/.test(r.url()) && r.status() < 300, { timeout: 60000 });
  await staff.locator('.page button', { hasText: 'Get instant quote' }).click();
  const qj = await (await qResp).json();
  const quoteID = qj.id || qj.quote?.id || qj.quote_id;
  await see('Your quote', 60000);
  const rq = await pwRequest.newContext();
  const r = await rq.post(CE + `/v1/quotes/${quoteID}/confirm`, { headers: { Authorization: S.auth, 'X-Tenant-ID': REHEARSAL } });
  const body = (await r.text()).slice(0, 200);
  observe('business-rule', r.status() < 300 ? 'bug' : 'pass', 'Unpaid quote confirmed straight into a booking through POST /v1/quotes/{id}/confirm', { quoteFound: !!quoteID, httpStatus: r.status(), body, role: 'platform-admin in Film Rehearsal; any write-scope role (dispatcher, concierge) has the same scope' });
});

test('W-10 staff send the payment link from Waiting for payment (BUG-01 fix)', async () => {
  await nav('Dispatch board');
  const card = staff.locator('#open-requests');
  await card.waitFor({ timeout: 30000 });
  const row = card.locator('tr', { hasText: `QA Guest 12161526` }).first();
  await row.waitFor({ timeout: 30000 });
  const from = await row.locator('td').nth(4).innerText();
  await row.getByRole('button', { name: 'Payment link' }).click();
  const link = await row.getByText('Payment link (copied)').innerText({ timeout: 30000 });
  const testPay = await row.getByRole('button', { name: 'Record test payment' }).count();
  await shot(staff, 'W-10-waiting-for-payment');
  observe('workflow', link ? 'pass' : 'bug', 'Website request on the Waiting for payment card; payment link issued', { from: from.split('\n')[0], link: link.replace(/token=\S+/, 'token=…').slice(0, 120), testPaymentButton: testPay });
  expect(from).toContain('Website');
});
