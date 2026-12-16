// LiveryOS (Frappe/ERPNext app at liveryos.newfire.app): sign-in, the main desk pages, sign-up, guest API access.
// Read-only: opens lists and forms, never saves.
const { test, expect, request: pwRequest } = require('@playwright/test');
const { LV, LV_CREDS, observe, shot, watch } = require('./helpers');

test.describe.configure({ mode: 'serial' });
let page, w;

test('L-01 sign-up and guest access', async ({ browser }) => {
  const ctx = await browser.newContext(); const p = await ctx.newPage(); const pw = watch(p);
  await p.goto(LV + '/login', { waitUntil: 'networkidle' });
  const body = await p.innerText('body');
  const signup = /sign ?up|create (an )?account|don't have an account/i.test(body);
  await shot(p, 'L-01-login');
  observe('liveryos', signup ? 'finding' : 'pass', 'LiveryOS login page offers self sign-up?', { signupOffered: signup, keycloakButton: /Login with Keycloak/.test(body) });
  const rq = await pwRequest.newContext();
  const who = await rq.get(LV + '/api/method/frappe.auth.get_logged_user');
  const rides = await rq.get(LV + '/api/resource/Livery Ride?limit_page_length=1');
  const drivers = await rq.get(LV + '/api/resource/Driver?limit_page_length=1');
  const signupApi = await rq.post(LV + '/api/method/frappe.core.doctype.user.user.sign_up', { form: { email: 'qa-not-real@example.invalid', full_name: 'QA', redirect_to: '' } });
  const sjson = await signupApi.text();
  observe('liveryos-security', who.status() >= 400 && rides.status() >= 400 && drivers.status() >= 400 ? 'pass' : 'bug',
    'Guest (no session) cannot read rides, drivers or user', { who: who.status(), rides: rides.status(), drivers: drivers.status() });
  observe('liveryos-security', /disabled|not allowed|Sign Up is disabled/i.test(sjson) || signupApi.status() >= 400 ? 'pass' : 'finding',
    'Frappe sign_up API refuses new accounts', { status: signupApi.status(), body: sjson.slice(0, 160) });
  const hdr = (await rq.get(LV + '/login')).headers();
  observe('liveryos-security', 'info', 'LiveryOS security headers', {
    hsts: hdr['strict-transport-security'] || null, xfo: hdr['x-frame-options'] || null, csp: hdr['content-security-policy'] ? 'set' : null, xcto: hdr['x-content-type-options'] || null });
  await ctx.close();
});

test('L-02 ops signs in through Keycloak and lands on the desk', async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  page = await ctx.newPage(); w = watch(page);
  await page.goto(LV + '/login', { waitUntil: 'networkidle' });
  await page.getByText('Login with Keycloak').first().click();
  await page.waitForSelector('#username', { timeout: 60000 });
  await page.fill('#username', 'liveryos.ops'); await page.fill('#password', LV_CREDS['liveryos.ops']);
  await page.click('#kc-login');
  await page.waitForURL(/liveryos\.newfire\.app\/(app|desk)/, { timeout: 90000 });
  await page.waitForTimeout(3000);
  await shot(page, 'L-02-desk');
  observe('liveryos', 'pass', 'liveryos.ops signs in with Keycloak', { url: page.url().replace(LV, '') });
});

const PAGES = ['/app/livery-ride', '/app/driver', '/app/vehicle', '/app/sales-order', '/app/sales-invoice', '/app/customer', '/app/livery-ride/new'];
test('L-03 main desk pages open without errors', async () => {
  const res = [];
  for (const p of PAGES) {
    const before = w.pageErrors.length, bf = w.failed.length;
    await page.goto(LV + p, { waitUntil: 'domcontentloaded', timeout: 90000 });
    const ok = await page.waitForFunction("() => window.cur_frm || document.querySelector('.list-row, .no-result, .frappe-list, .result')", null, { timeout: 60000 }).then(() => true, () => false);
    await page.waitForTimeout(1500);
    const txt = await page.innerText('body');
    const denied = /Not permitted|Insufficient Permission|No permission/i.test(txt);
    const rows = await page.locator('.list-row-container').count();
    res.push({ p, ok, denied, rows, newErrors: w.pageErrors.slice(before), newFailed: w.failed.slice(bf).filter((x) => !/socket\.io/.test(x)).slice(0, 4) });
    await shot(page, 'L-03' + p.replace(/\//g, '_'));
  }
  for (const r of res) observe('liveryos', r.ok && !r.newErrors.length ? 'pass' : (r.denied ? 'info' : 'bug'), `LiveryOS page ${r.p}`, r);
  expect(res.filter((r) => r.ok).length).toBeGreaterThan(3);
});

test('L-04 ops cannot open system administration', async () => {
  const out = {};
  for (const p of ['/app/user', '/app/system-settings', '/app/role', '/app/error-log']) {
    await page.goto(LV + p, { waitUntil: 'domcontentloaded', timeout: 90000 }); await page.waitForTimeout(3500);
    const txt = await page.innerText('body');
    out[p] = /Not permitted|Insufficient Permission|No permission|not allowed/i.test(txt) ? 'denied' : 'OPEN';
  }
  await shot(page, 'L-04-admin');
  const open = Object.entries(out).filter(([, v]) => v === 'OPEN').map(([k]) => k);
  observe('liveryos-security', open.length ? 'finding' : 'pass', 'Ops role and system admin pages', { out, note: 'OPEN = page rendered without a permission message; check whether the role should see it' });
});

test('L-05 sign out ends the session', async () => {
  await page.goto(LV + '/api/method/logout'); await page.waitForTimeout(2000);
  await page.goto(LV + '/app/livery-ride', { waitUntil: 'domcontentloaded' }); await page.waitForTimeout(3000);
  const back = /\/login/.test(page.url()) || /Login with Keycloak|Login/.test(await page.innerText('body'));
  observe('liveryos-security', back ? 'pass' : 'bug', 'After sign-out the desk asks for sign-in again', { url: page.url().replace(LV, '') });
  expect(back).toBeTruthy();
});
