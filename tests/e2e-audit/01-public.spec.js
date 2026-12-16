// Phase 3-4: a first-time visitor. Platform root, every business website from the public sitemap, every link on
// them, the guest booking form (the only public sign-up: a guest gives name + phone and becomes a client), its
// validation, and the four viewport sizes. Guest bookings go to Film Rehearsal (site "marina-crest") only.
const { test, expect } = require('@playwright/test');
const { CE, RUN, observe, shot, watch, overflow, VIEWPORTS, ceLogin, REHEARSAL } = require('./helpers');

const SITES = ['tejo-luxe', 'marina-crest', 'demo-lagos', 'marina-crest-chauffeurs'];

test('P-01 platform root: what a new visitor sees at concierge.newfire.app', async ({ page }) => {
  const w = watch(page);
  await page.goto(CE + '/');
  await page.waitForLoadState('networkidle');
  const url = page.url();
  const isLogin = await page.locator('#username').count() > 0;
  const body = (await page.innerText('body')).slice(0, 400);
  await shot(page, 'P-01-root');
  observe('public', isLogin ? 'finding' : 'pass', 'Platform root opens straight onto the staff sign-in', { url, body: body.replace(/\s+/g, ' ').slice(0, 200), errors: w.pageErrors });
  // A brand-new visitor has no product page, no sign-up and no "what is this" at the root.
  const hasRegister = await page.getByRole('link', { name: /register|sign up|create account/i }).count();
  observe('public', hasRegister ? 'pass' : 'finding', 'Sign-in page offers no way to create an account (Keycloak registration off)', { hasRegister });
  expect(w.pageErrors).toEqual([]);
});

test('P-02 Keycloak self-registration is refused', async ({ page }) => {
  await page.goto('https://keycloak-servers.newfire.app/realms/concierge/protocol/openid-connect/registrations?client_id=concierge-console&response_type=code&redirect_uri=' + encodeURIComponent(CE + '/'));
  const text = await page.innerText('body');
  await shot(page, 'P-02-registration');
  const refused = /Registration not allowed/i.test(text);
  observe('auth', refused ? 'blocked' : 'finding', 'Self-registration endpoint', { refused });
  expect(refused).toBeTruthy();
});

for (const slug of SITES) {
  test(`P-03 ${slug}: site loads, every link resolves, no script errors`, async ({ page, request }) => {
    const w = watch(page);
    const res = await page.goto(`${CE}/site/${slug}/`);
    expect(res.status()).toBe(200);
    await page.waitForLoadState('networkidle');
    const title = await page.title();
    await shot(page, `P-03-${slug}-home`);
    const links = await page.$$eval('a[href]', (as) => [...new Set(as.map((a) => a.href))]);
    const bad = [];
    for (const href of links) {
      if (href.startsWith('mailto:') || href.startsWith('tel:') || href.includes('#')) continue;
      if (/fonts\.g|wa\.me|instagram|facebook|twitter|linkedin|tiktok/.test(href)) continue; // third parties: not fetched
      const r = await request.get(href, { maxRedirects: 5, failOnStatusCode: false });
      if (r.status() >= 400) bad.push(`${r.status()} ${href}`);
    }
    // In-page anchors must have a target.
    const anchors = await page.$$eval('a[href^="#"]', (as) => as.map((a) => a.getAttribute('href')).filter((h) => h.length > 1 && !document.querySelector(h)));
    const imgs = await page.$$eval('img', (is) => is.filter((i) => i.complete && i.naturalWidth === 0).map((i) => i.src));
    const legal = await page.getByRole('link', { name: /privacy|terms|cookie|legal|imprint|contact/i }).count();
    observe('public', bad.length || anchors.length || imgs.length ? 'finding' : 'pass', `${slug}: links, anchors, images`, { title, links: links.length, bad, deadAnchors: anchors, brokenImages: imgs });
    observe('public', legal ? 'pass' : 'finding', `${slug}: no privacy, terms or contact page linked`, { legal });
    expect(bad, 'broken links').toEqual([]);
    expect(anchors, 'anchors with no target').toEqual([]);
    expect(imgs, 'broken images').toEqual([]);
    expect(w.pageErrors).toEqual([]);
  });
}

test('P-04 "Book now" takes a guest to the public form, not the staff sign-in', async ({ page }) => {
  await page.goto(`${CE}/site/tejo-luxe/`);
  await page.getByRole('link', { name: /^Book now$/ }).first().click();
  await page.waitForLoadState('networkidle');
  const onForm = /\/site\/tejo-luxe\/request/.test(page.url());
  const onLogin = await page.locator('#username').count() > 0;
  await shot(page, 'P-04-book-now');
  observe('public', onForm && !onLogin ? 'pass' : 'bug', 'Book now lands on the public booking form', { url: page.url().replace(/\?.*/, ''), onLogin });
  expect(onForm).toBeTruthy();
  // Prices show in the business's currency (Tejo Luxe is EUR).
  const opts = await page.locator('select[name=service] option').allInnerTexts();
  observe('public', opts.some((o) => /EUR/.test(o)) ? 'pass' : 'bug', 'Tejo Luxe form prices in EUR', { opts });
});

// Fill the guest form like a person: wait longer than the 3 s anti-bot minimum.
async function fillForm(page, v) {
  const sel = page.locator('select[name=service]');
  if (v.service !== null) await sel.selectOption({ index: v.service ?? 1 });
  for (const [k, val] of Object.entries({ pickup: v.pickup, dropoff: v.dropoff, date: v.date, time: v.time, passengers: v.passengers, name: v.name, phone: v.phone, email: v.email, notes: v.notes })) {
    if (val !== undefined) await page.locator(`[name=${k}]`).fill(String(val));
  }
}
const lisbonDate = (days) => new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Lisbon' }).format(new Date(Date.now() + days * 86400000));

test('P-05 guest books on the website and the request reaches the business (Film Rehearsal)', async ({ page, browser }) => {
  const w = watch(page);
  const phone = '+35191' + RUN.slice(-7).padStart(7, '0');
  const name = `QA Guest ${RUN}`;
  await page.goto(`${CE}/site/marina-crest/request?channel=seo&utm_campaign=qa-audit`);
  await fillForm(page, { pickup: 'Lisbon Airport, Terminal 1', dropoff: 'Bairro Alto Hotel, Lisbon', date: lisbonDate(3), time: '10:30', passengers: 2, name, phone, email: `qa.guest.${RUN}@example.com`, notes: 'QA audit — flight TP1350' });
  await page.waitForTimeout(3500);
  await page.getByRole('button', { name: /Send my request/ }).click();
  await page.waitForLoadState('networkidle');
  const text = await page.innerText('body');
  await shot(page, 'P-05-received');
  const ref = (text.match(/\b([0-9A-F]{8})\b/) || [])[1];
  observe('public', ref ? 'pass' : 'bug', 'Guest booking confirmation shows a reference', { ref, excerpt: text.replace(/\s+/g, ' ').slice(0, 300) });
  expect(ref, 'reference on the confirmation page').toBeTruthy();
  // The business must actually have it. Film Rehearsal has no staff login of its own (marina.* belong to Marina
  // Crest Chauffeurs), so the platform admin looks inside Film Rehearsal.
  const ctx = await browser.newContext(); const sp = await ctx.newPage();
  await ceLogin(sp, 'platform.admin', { tenant: REHEARSAL });
  await sp.goto(CE + '/clients'); await sp.waitForLoadState('networkidle');
  await sp.getByPlaceholder(/name, email or phone/i).fill(name);
  await sp.getByRole('button', { name: 'Search' }).click();
  const seen = await sp.getByText(name).first().waitFor({ timeout: 30000 }).then(() => true, () => false);
  await shot(sp, 'P-05-staff-clients');
  observe('cross-role', seen ? 'pass' : 'bug', 'Website guest appears in the business CRM (Clients)', { name });
  // And as a request on the concierge desk.
  await sp.goto(CE + '/console'); await sp.waitForLoadState('networkidle');
  const onDesk = await sp.getByText(name).first().waitFor({ timeout: 20000 }).then(() => true, () => false);
  await shot(sp, 'P-05-staff-desk');
  observe('cross-role', onDesk ? 'pass' : 'finding', 'Website request visible on the Concierge desk', { name });
  await ctx.close();
  expect(seen).toBeTruthy();
  expect(w.pageErrors).toEqual([]);
});

test('P-06 guest form validation: empty, bad phone, bad e-mail, past date, too many guests, XSS-looking name', async ({ page }) => {
  const cases = [
    ['empty submit (browser-required fields)', { service: null }, /./, true],
    ['bad phone', { pickup: 'A', dropoff: 'B', date: lisbonDate(2), time: '09:00', passengers: 1, name: 'QA Bad Phone', phone: 'abc' }, /phone number/i],
    ['bad e-mail', { pickup: 'A', dropoff: 'B', date: lisbonDate(2), time: '09:00', passengers: 1, name: 'QA Bad Mail', phone: '+351910000001', email: 'not-an-email' }, /e-mail address/i],
    ['date in the past', { pickup: 'A', dropoff: 'B', date: lisbonDate(-2), time: '09:00', passengers: 1, name: 'QA Past', phone: '+351910000002' }, /already passed/i],
    ['51 guests', { pickup: 'A', dropoff: 'B', date: lisbonDate(2), time: '09:00', passengers: 51, name: 'QA Crowd', phone: '+351910000003' }, /1 to 50/i],
    ['2 years ahead', { pickup: 'A', dropoff: 'B', date: lisbonDate(730), time: '09:00', passengers: 1, name: 'QA Far', phone: '+351910000004' }, /year ahead/i],
  ];
  for (const [label, v, want, browserBlocks] of cases) {
    await page.goto(`${CE}/site/marina-crest/request`);
    // The browser's own checks (required, type=email, min date) are switched off so the SERVER's checks are tested;
    // the browser blocking alone would not stop a script.
    if (!browserBlocks) await page.evaluate(() => { document.querySelector('form').noValidate = true; });
    await fillForm(page, v);
    await page.waitForTimeout(3300);
    await page.getByRole('button', { name: /Send my request/ }).click();
    await page.waitForLoadState('networkidle');
    const stillOnForm = await page.locator('select[name=service]').count() > 0;
    const text = await page.innerText('body');
    const received = /Request received|Thank you|we have your request/i.test(text);
    const ok = browserBlocks ? stillOnForm && !received : (want.test(text) && !received);
    observe('validation', ok ? 'pass' : 'bug', `Guest form: ${label}`, { stillOnForm, received, excerpt: text.replace(/\s+/g, ' ').slice(0, 200) });
    await shot(page, `P-06-${label.replace(/\W+/g, '-')}`);
    expect.soft(ok, label).toBeTruthy();
    // Typed values are kept after a server-side error.
    if (!browserBlocks && v.name) expect.soft(await page.locator('[name=name]').inputValue(), `${label}: name kept`).toBe(v.name);
  }
});

test('P-07 duplicate submission (double click) books once', async ({ page }) => {
  const name = `QA Double ${RUN}`;
  await page.goto(`${CE}/site/marina-crest/request`);
  await fillForm(page, { pickup: 'Lisbon Airport', dropoff: 'Alfama, Lisbon', date: lisbonDate(4), time: '11:00', passengers: 1, name, phone: '+35192' + RUN.slice(-7).padStart(7, '0') });
  await page.waitForTimeout(3300);
  const btn = page.getByRole('button', { name: /Send my request/ });
  await btn.dblclick();
  await page.waitForLoadState('networkidle');
  observe('validation', 'info', 'Double-click submitted; request count verified in the DB check (DATA_INTEGRITY)', { name });
});

test('P-08 unknown business and unknown service give a proper 404', async ({ request }) => {
  const a = await request.get(`${CE}/site/no-such-business-${RUN}/`, { failOnStatusCode: false });
  const b = await request.get(`${CE}/site/tejo-luxe/book/00000000-0000-0000-0000-000000000000`, { failOnStatusCode: false });
  observe('public', a.status() === 404 && b.status() === 404 ? 'pass' : 'bug', 'Unknown site / service return 404', { site: a.status(), service: b.status() });
  expect(a.status()).toBe(404);
  expect(b.status()).toBe(404);
});

for (const [vp, size] of Object.entries(VIEWPORTS)) {
  test(`P-09 responsive ${vp}: home, service page and booking form`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport: size, isMobile: vp === 'mobile', hasTouch: vp !== 'desktop' && vp !== 'laptop' });
    const page = await ctx.newPage();
    const out = {};
    for (const [n, u] of [['home', '/site/tejo-luxe/'], ['service', '/site/tejo-luxe/book/6ba8cd56-8738-4820-882b-405445f952f4'], ['form', '/site/tejo-luxe/request']]) {
      await page.goto(CE + u); await page.waitForLoadState('networkidle');
      out[n] = await overflow(page);
      await shot(page, `P-09-${vp}-${n}`);
    }
    const over = Object.entries(out).filter(([, o]) => o.over);
    observe('ux', over.length ? 'bug' : 'pass', `Public pages at ${vp} (${size.width}px): sideways scroll`, { over: over.map(([n, o]) => ({ n, sw: o.scrollWidth, culprits: o.culprits })) });
    await ctx.close();
    expect(over.map(([n]) => n)).toEqual([]);
  });
}
