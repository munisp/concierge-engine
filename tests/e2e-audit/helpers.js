// Shared helpers: test logins (read from ~/.concierge-dev-login, never printed), evidence capture, and a log of
// observations the reports are written from (qa-reports/evidence/observations.jsonl).
const fs = require('fs'), os = require('os'), path = require('path');
const EVID = path.join(__dirname, '..', '..', 'qa-reports', 'evidence');
fs.mkdirSync(path.join(EVID, 'shots'), { recursive: true });
const readCreds = (f) => Object.fromEntries(fs.readFileSync(os.homedir() + '/' + f, 'utf8').split('\n')
  .filter((l) => /^[a-z.0-9_-]+: /.test(l) && !l.startsWith('https')).map((l) => [l.split(': ')[0], l.slice(l.indexOf(': ') + 2).trim()]));
const CE_CREDS = readCreds('.concierge-dev-login');
const LV_CREDS = readCreds('.liveryos-dev-login');
const CE = 'https://concierge.newfire.app', LV = 'https://liveryos.newfire.app';
const REHEARSAL = 'e1fe9494-db12-4dfc-853c-2afb44b2bc8d', LAGOS_SLUG = 'demo-lagos', TEJO = '1449c996-9148-46ba-9650-7e368e9be11f';
const RUN = process.env.QA_RUN || new Date().toISOString().slice(5, 16).replace(/[-:T]/g, '');

function observe(area, status, title, detail = {}) {
  fs.appendFileSync(path.join(EVID, 'observations.jsonl'), JSON.stringify({ ...detail, t: new Date().toISOString(), run: RUN, area, status, title }) + '\n');
}

async function shot(page, name, full = true) {
  const p = path.join(EVID, 'shots', `${name}.png`);
  await page.screenshot({ path: p, fullPage: full }).catch(() => {});
  return path.relative(path.join(EVID, '..'), p);
}

// Watch a page for console errors, uncaught exceptions and failed (>=400 or aborted) requests.
function watch(page) {
  const w = { console: [], pageErrors: [], failed: [] };
  page.on('console', (m) => { if (m.type() === 'error') w.console.push(m.text().slice(0, 300)); });
  page.on('pageerror', (e) => w.pageErrors.push(String(e).slice(0, 300)));
  page.on('response', (r) => { if (r.status() >= 400) w.failed.push(`${r.status()} ${r.request().method()} ${r.url().replace(/token=[^&]+/, 'token=…').slice(0, 200)}`); });
  page.on('requestfailed', (r) => { const f = r.failure()?.errorText || ''; if (!/ERR_ABORTED/.test(f)) w.failed.push(`FAILED ${r.method()} ${r.url().slice(0, 200)} ${f}`); });
  return w;
}

// Sign in to the console through Keycloak, as a real user does.
async function ceLogin(page, user, { tenant } = {}) {
  await page.goto(CE + '/capture');
  await page.waitForSelector('#username', { timeout: 90000 });
  await page.fill('#username', user);
  await page.fill('#password', CE_CREDS[user]);
  await page.click('#kc-login');
  await page.waitForSelector('.session, .partner-desk, [data-partner-desk], h1', { timeout: 90000 });
  if (tenant) {
    await page.evaluate((t) => localStorage.setItem('ce_tenant_id', t), tenant);
    await page.reload();
    await page.waitForSelector('.session', { timeout: 60000 });
  }
}

// The bearer token the console is using (captured from its own API calls), for API-level authorization checks.
async function bearerOf(page) {
  let tok = '';
  const h = (r) => { const a = r.headers()['authorization']; if (a && r.url().includes('/v1/')) tok = a; };
  page.on('request', h);
  await page.reload(); await page.waitForTimeout(4000);
  page.off('request', h);
  return tok;
}

// Elements wider than the viewport (sideways scroll).
async function overflow(page) {
  return page.evaluate(() => {
    const w = document.documentElement.clientWidth;
    const over = document.documentElement.scrollWidth > w + 1;
    const culprits = [];
    if (over) for (const el of document.querySelectorAll('body *')) {
      const r = el.getBoundingClientRect();
      if (r.right > w + 1 && r.width > 0 && getComputedStyle(el).position !== 'fixed') {
        culprits.push((el.tagName + '.' + (el.className || '').toString().split(' ')[0]).slice(0, 60));
        if (culprits.length > 5) break;
      }
    }
    return { over, scrollWidth: document.documentElement.scrollWidth, width: w, culprits };
  });
}

const VIEWPORTS = { desktop: { width: 1440, height: 900 }, laptop: { width: 1280, height: 800 }, tablet: { width: 768, height: 1024 }, mobile: { width: 390, height: 844 } };

module.exports = { CE, LV, CE_CREDS, LV_CREDS, REHEARSAL, TEJO, LAGOS_SLUG, RUN, EVID, observe, shot, watch, ceLogin, bearerOf, overflow, VIEWPORTS };
