// Phase 14: authorization enforced by the server, not the console. Each role's own token (captured from its
// browser session) calls the API directly. Write probes send an empty body to routes whose write-scope check runs
// before validation, so an allowed caller gets 400/422 and nothing is changed; a refused caller gets 403.
const { test, expect, request: pwRequest } = require('@playwright/test');
const { CE, REHEARSAL, RUN, observe, shot, ceLogin, bearerOf } = require('./helpers');

const tokens = {};
async function tokenFor(browser, user, tenant) {
  if (tokens[user]) return tokens[user];
  const ctx = await browser.newContext(); const page = await ctx.newPage();
  await ceLogin(page, user, { tenant });
  tokens[user] = { auth: await bearerOf(page), ctx, page };
  return tokens[user];
}
const api = async (method, path, { auth, tenant, data, headers = {} } = {}) => {
  const rq = await pwRequest.newContext();
  const h = { ...headers }; if (auth) h.Authorization = auth; if (tenant) h['X-Tenant-ID'] = tenant;
  const r = await rq.fetch(CE + path, { method, headers: h, data, failOnStatusCode: false });
  let body = ''; try { body = await r.text(); } catch {}
  await rq.dispose();
  return { status: r.status(), body };
};

test.describe.configure({ mode: 'serial' });

test('S-01 no token: API refuses, even with a business id or a forged gateway header', async () => {
  const plain = await api('GET', '/v1/clients?q=a');
  const withTenant = await api('GET', '/v1/clients?q=a', { tenant: REHEARSAL });
  const forged = await api('GET', '/v1/clients?q=a', { tenant: REHEARSAL, headers: { 'X-CE-Gateway': '1', 'X-Forwarded-For': '10.0.0.1' } });
  // An unsigned ("alg: none") token claiming platform-admin, built here so no JWT-shaped literal sits in the repo.
  const b64 = (o) => Buffer.from(JSON.stringify(o)).toString('base64url');
  const unsigned = `${b64({ alg: 'none' })}.${b64({ role: 'platform-admin' })}.`;
  const garbage = await api('GET', '/v1/clients?q=a', { auth: `Bearer ${unsigned}` });
  const res = { plain: plain.status, withTenant: withTenant.status, forged: forged.status, unsignedToken: garbage.status };
  const ok = Object.values(res).every((s) => s === 401 || s === 403);
  observe('security', ok ? 'pass' : 'bug', 'Unauthenticated / forged requests are refused', res);
  expect(ok, JSON.stringify(res)).toBeTruthy();
});

test('S-02 a business user cannot switch business with X-Tenant-ID', async ({ browser }) => {
  const o = await tokenFor(browser, 'marina.owner');
  const own = await api('GET', '/v1/tenant', { auth: o.auth });
  const other = await api('GET', '/v1/tenant', { auth: o.auth, tenant: REHEARSAL });
  const ownName = JSON.parse(own.body).name, otherName = other.status === 200 ? JSON.parse(other.body).name : `(${other.status})`;
  const ok = own.status === 200 && (other.status !== 200 || otherName === ownName);
  observe('security', ok ? 'pass' : 'bug', 'X-Tenant-ID is ignored for business users', { ownName, withRehearsalHeader: otherName });
  expect(ok).toBeTruthy();
});

test('S-03 cross-business record access (IDOR): Demo Lagos owner asks for a Marina Crest client by id', async ({ browser }) => {
  const m = await tokenFor(browser, 'marina.owner');
  const list = JSON.parse((await api('GET', '/v1/clients?q=', { auth: m.auth })).body || '[]');
  const victim = (Array.isArray(list) ? list : list.clients || [])[0];
  test.skip(!victim, 'Marina Crest has no clients to probe with');
  const l = await tokenFor(browser, 'lagos.owner');
  const probes = {}, bodies = {};
  for (const p of [`/v1/clients/${victim.id}`, `/v1/clients/${victim.id}/360`, `/v1/clients/${victim.id}/export`, `/v1/clients/${victim.id}/preferences`]) {
    const r = await api('GET', p, { auth: l.auth });
    probes[p.replace(victim.id, '{id}')] = r.status;
    bodies[p.replace(victim.id, '{id}')] = (r.body || '').slice(0, 120);
  }
  const patch = await api('PATCH', `/v1/clients/${victim.id}`, { auth: l.auth, data: {} });
  probes['PATCH /v1/clients/{id} (empty)'] = patch.status;
  // A 200 with an empty list is the tenant-filtered query finding nothing: no data crossed. Anything else is a leak.
  const leaked = Object.entries(probes).filter(([k, s]) => (s === 200 || s === 204) && !/^\s*(\[\]|null|\{\})?\s*$/.test(bodies[k] ?? ''));
  observe('security', leaked.length ? 'bug' : 'pass', 'Other business\'s client by id', { probes, bodies, victimName: victim.full_name ? '(set)' : '(none)' });
  expect(leaked).toEqual([]);
});

test('S-04 read-only roles cannot write; write roles can', async ({ browser }) => {
  const out = {};
  for (const u of ['marina.viewer', 'marina.dispatcher', 'marina.concierge', 'marina.owner']) {
    const t = await tokenFor(browser, u);
    out[u] = {
      'POST /v1/catalog {}': (await api('POST', '/v1/catalog', { auth: t.auth, data: {} })).status,
      'PUT /v1/tenant/autonomy {dial:0} (value it already has)': (await api('PUT', '/v1/tenant/autonomy', { auth: t.auth, data: { dial: 0 } })).status,
      'GET /v1/platform/tenants': (await api('GET', '/v1/platform/tenants', { auth: t.auth })).status,
    };
  }
  const viewerWrites = Object.entries(out['marina.viewer']).filter(([k, s]) => !k.startsWith('GET') && s !== 403);
  const nonAdminPlatform = Object.entries(out).filter(([, v]) => v['GET /v1/platform/tenants'] === 200);
  observe('security', viewerWrites.length ? 'bug' : 'pass', 'Viewer write attempts refused (403)', { matrix: out });
  observe('security', nonAdminPlatform.length ? 'bug' : 'pass', 'Only platform admin lists all businesses', { who: nonAdminPlatform.map(([u]) => u) });
  const autonomy = out['marina.dispatcher']['PUT /v1/tenant/autonomy {dial:0} (value it already has)'];
  observe('security', autonomy === 403 ? 'pass' : 'finding', 'Dispatcher may change the AI autonomy dial (owner setting)?', { dispatcherStatus: autonomy });
  expect(viewerWrites).toEqual([]);
  expect(nonAdminPlatform).toEqual([]);
});

test('S-05 read-only viewer can export a client\'s full personal data file', async ({ browser }) => {
  const v = await tokenFor(browser, 'marina.viewer');
  const list = JSON.parse((await api('GET', '/v1/clients?q=', { auth: v.auth })).body || '[]');
  const c = (Array.isArray(list) ? list : list.clients || [])[0];
  test.skip(!c, 'no clients');
  const exp = await api('GET', `/v1/clients/${c.id}/export`, { auth: v.auth });
  const keys = exp.status === 200 ? Object.keys(JSON.parse(exp.body)).slice(0, 12) : [];
  observe('security', exp.status === 200 ? 'finding' : 'pass', 'Viewer can download a client\'s data export (DSAR file) and list all clients', { status: exp.status, listed: (Array.isArray(list) ? list : []).length, exportKeys: keys });
});

test('S-06 partner desk token cannot use staff endpoints', async ({ browser }) => {
  const ctx = await browser.newContext(); const page = await ctx.newPage();
  await ceLogin(page, 'rehearsal.miradouro');
  const auth = await bearerOf(page);
  await shot(page, 'S-06-partner-desk');
  const res = {};
  for (const p of ['/v1/clients?q=', '/v1/tenant', '/v1/bookings', '/v1/partners', '/v1/catalog']) res[p] = (await api('GET', p, { auth, tenant: REHEARSAL })).status;
  res['/v1/partner/me'] = (await api('GET', '/v1/partner/me', { auth })).status;
  const leaked = Object.entries(res).filter(([p, s]) => !p.startsWith('/v1/partner/') && s === 200);
  observe('security', leaked.length ? 'bug' : 'pass', 'Partner token on staff routes', res);
  await ctx.close();
  expect(leaked).toEqual([]);
});

test('S-07 tampered or swapped signed links are refused', async () => {
  const bad = ['/v1/track/abc.def', '/v1/trips/abc.def', '/v1/portal/abc.def', '/quote/abc.def'];
  const res = {};
  for (const p of bad) res[p] = (await api('GET', p)).status;
  const ok = Object.values(res).every((s) => s >= 400 && s < 500);
  observe('security', ok ? 'pass' : 'bug', 'Forged signed links', res);
  expect(ok).toBeTruthy();
});

test('S-08 script in a guest\'s name does not run in the console (stored XSS)', async ({ page, browser }) => {
  const payload = `QA XSS ${RUN} <img src=x onerror="window.__xss=1">`;
  await page.goto(`${CE}/site/marina-crest/request`);
  await page.locator('select[name=service]').selectOption({ index: 1 });
  const d = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Lisbon' }).format(new Date(Date.now() + 5 * 86400000));
  for (const [k, v] of Object.entries({ pickup: 'Lisbon Airport <script>window.__xss=2</script>', dropoff: 'Chiado', date: d, time: '12:00', passengers: '1', name: payload, phone: '+35196' + RUN.slice(-7).padStart(7, '0'), notes: '"><svg onload=window.__xss=3>' })) await page.locator(`[name=${k}]`).fill(v);
  await page.waitForTimeout(3400);
  await page.getByRole('button', { name: /Send my request/ }).click();
  await page.waitForLoadState('networkidle');
  const echoed = await page.evaluate(() => window.__xss);
  const ctx = await browser.newContext(); const sp = await ctx.newPage();
  let dialog = false; sp.on('dialog', (dl) => { dialog = true; dl.dismiss(); });
  await ceLogin(sp, 'platform.admin', { tenant: REHEARSAL });
  await sp.goto(CE + '/clients'); await sp.getByPlaceholder(/name, email or phone/i).fill(`QA XSS ${RUN}`);
  await sp.getByRole('button', { name: 'Search' }).click();
  await sp.waitForTimeout(2500);
  const row = sp.locator('.page tr', { hasText: `QA XSS ${RUN}` }).first();
  const found = await row.count();
  if (found) { await row.getByText('360').click().catch(() => {}); await sp.waitForTimeout(3000); }
  const ran = await sp.evaluate(() => window.__xss);
  await shot(sp, 'S-08-xss-client');
  let ran2 = null;
  for (const r of ['/dispatch', '/leads', '/console']) { await sp.goto(CE + r); await sp.waitForTimeout(2500); ran2 = ran2 || await sp.evaluate(() => window.__xss); }
  observe('security', echoed || ran || ran2 || dialog ? 'bug' : 'pass', 'Stored script in guest name/pickup/notes', { guestFound: found, formPage: echoed ?? null, clients: ran ?? null, dispatchLeads: ran2 ?? null, dialog });
  await ctx.close();
  expect(echoed || ran || ran2 || dialog).toBeFalsy();
});

test('S-09 injection-looking search returns normally', async ({ browser }) => {
  const t = await tokenFor(browser, 'marina.owner');
  const res = {};
  for (const q of ["' OR 1=1 --", '%', '_', '\\', '"; DROP TABLE clients; --', 'a'.repeat(5000)]) {
    const r = await api('GET', '/v1/clients?q=' + encodeURIComponent(q), { auth: t.auth });
    res[q.slice(0, 24)] = `${r.status} ${r.status === 200 ? (JSON.parse(r.body) || []).length + ' rows' : r.body.slice(0, 60)}`;
  }
  const errors = Object.values(res).filter((v) => v.startsWith('5'));
  observe('security', errors.length ? 'bug' : 'pass', 'Search with injection-looking input', res);
  expect(errors).toEqual([]);
});

test('S-10 security headers on the console and a public site', async ({ request }) => {
  const out = {};
  for (const u of [CE + '/capture', CE + '/site/tejo-luxe/', CE + '/track?token=x']) {
    const r = await request.get(u, { failOnStatusCode: false });
    const h = r.headers();
    out[u.replace(CE, '')] = { csp: !!h['content-security-policy'], xfo: h['x-frame-options'] || null, hsts: !!h['strict-transport-security'], nosniff: h['x-content-type-options'] || null, referrer: h['referrer-policy'] || null };
  }
  const missing = Object.entries(out).filter(([, v]) => !v.csp && !v.xfo);
  observe('security', missing.length ? 'finding' : 'pass', 'Clickjacking / CSP / HSTS headers', out);
});

test('S-11 an access token still works after sign-out', async ({ browser }) => {
  const ctx = await browser.newContext(); const page = await ctx.newPage();
  await ceLogin(page, 'marina.viewer');
  const auth = await bearerOf(page);
  await page.getByRole('button', { name: 'Sign out' }).click();
  await page.waitForSelector('#username', { timeout: 60000 });
  await shot(page, 'S-11-after-signout');
  // Protected page after sign-out goes back to sign-in.
  await page.goto(CE + '/clients');
  const backToLogin = await page.locator('#username').waitFor({ timeout: 30000 }).then(() => true, () => false);
  const after = await api('GET', '/v1/tenant', { auth });
  observe('security', backToLogin ? 'pass' : 'bug', 'After sign-out, console pages need sign-in again', { backToLogin });
  observe('security', after.status === 200 ? 'finding' : 'pass', 'Old access token after sign-out', { status: after.status });
  await ctx.close();
  expect(backToLogin).toBeTruthy();
});

test('S-12 sign-in: wrong password, unknown user, brute-force protection message', async ({ browser }) => {
  const ctx = await browser.newContext(); const page = await ctx.newPage();
  await page.goto(CE + '/capture'); await page.waitForSelector('#username', { timeout: 60000 });
  const errText = async () => { await page.waitForSelector('#username'); await page.waitForTimeout(800);
    return (await page.locator('#input-error, .kc-feedback-text, .alert-error, .pf-c-alert__title, [id*=error], [class*=alert]').allInnerTexts()).join(' ').replace(/\s+/g, ' ').trim(); };
  await page.fill('#username', 'marina.viewer'); await page.fill('#password', 'definitely-wrong-' + RUN); await page.click('#kc-login');
  const msg1 = await errText();
  await shot(page, 'S-12-wrong-password');
  await page.fill('#username', 'no.such.user.' + RUN); await page.fill('#password', 'x'); await page.click('#kc-login');
  const msg2 = await errText();
  const forgot = await page.getByRole('link', { name: /forgot/i }).count();
  await shot(page, 'S-12-unknown-user');
  observe('auth', msg1 && msg1 === msg2 ? 'pass' : 'finding', 'Wrong password vs unknown user give the same message (no user enumeration)', { msg1, msg2 });
  observe('auth', forgot ? 'pass' : 'finding', 'Sign-in page has a "Forgot password" link', { forgot });
  await ctx.close();
  expect(msg1).toBeTruthy();
});
