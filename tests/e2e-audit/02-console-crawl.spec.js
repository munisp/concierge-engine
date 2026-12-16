// Phase 6-7 + 9: every console page as every staff role. Records script errors, failed API calls, visible error
// text, and whether write controls are offered to read-only roles. Screenshots per role and page.
const { test, expect } = require('@playwright/test');
const { CE, REHEARSAL, observe, shot, watch, ceLogin, overflow, VIEWPORTS } = require('./helpers');

const ROUTES = ['/capture', '/console', '/dispatch', '/cases', '/kyc', '/receipts', '/aging', '/geo', '/clients', '/leads',
  '/sequences', '/referrals', '/corporate', '/growth', '/insights', '/partners', '/catalog', '/studio', '/integrations',
  '/onboarding', '/settings', '/admin'];
const USERS = [
  ['platform.admin', REHEARSAL, 'platform-admin'],
  ['marina.owner', null, 'tenant-owner'],
  ['marina.concierge', null, 'concierge'],
  ['marina.dispatcher', null, 'dispatcher'],
  ['marina.viewer', null, 'viewer'],
  ['lagos.owner', null, 'tenant-owner'],
];

for (const [user, tenant, role] of USERS) {
  test(`C-01 ${user} (${role}): every console page`, async ({ page }) => {
    test.setTimeout(900000);
    const w = watch(page);
    await ceLogin(page, user, { tenant });
    const who = (await page.locator('.session').innerText()).replace(/\s+/g, ' ');
    observe('auth', 'pass', `${user} signs in`, { who });
    const results = [];
    for (const r of ROUTES) {
      const before = { c: w.console.length, p: w.pageErrors.length, f: w.failed.length };
      await page.goto(CE + r);
      await page.waitForLoadState('networkidle', { timeout: 60000 }).catch(() => {});
      await page.waitForTimeout(800);
      const text = await page.locator('main.page').innerText().catch(() => '');
      const errorText = (text.match(/[^\n]*(forbidden|error|failed|not found|went wrong|unauthori[sz]ed|undefined|NaN|\[object Object\])[^\n]*/gi) || []).slice(0, 4);
      const writeButtons = await page.locator('main.page button:not([disabled])').evaluateAll((bs) => bs.map((b) => b.innerText.trim()).filter((t) => /save|create|add|new|send|assign|issue|delete|remove|publish|confirm|import|generate|mark/i.test(t)).slice(0, 6));
      const res = {
        route: r, pageErrors: w.pageErrors.slice(before.p), failed: w.failed.slice(before.f).filter((x) => !/favicon/.test(x)),
        console: w.console.slice(before.c).slice(0, 3), errorText, writeButtons, chars: text.length,
      };
      results.push(res);
      await shot(page, `C-01-${user}-${r.slice(1)}`);
    }
    const broken = results.filter((x) => x.pageErrors.length || x.failed.length || x.errorText.length);
    for (const b of broken) observe('console', 'finding', `${user} ${b.route}: errors on load`, b);
    if (role === 'viewer') {
      const offered = results.filter((x) => x.writeButtons.length).map((x) => ({ route: x.route, buttons: x.writeButtons }));
      observe('authz', offered.length ? 'finding' : 'pass', `Read-only viewer is offered write buttons on ${offered.length} pages`, { offered });
    }
    require('fs').writeFileSync(require('path').join(__dirname, '..', '..', 'qa-reports', 'evidence', `crawl-${user}.json`), JSON.stringify(results, null, 1));
    expect.soft(results.flatMap((x) => x.pageErrors), 'uncaught script errors').toEqual([]);
  });
}

// Phase 12: the console on smaller screens (owner), every page.
for (const vp of ['tablet', 'mobile']) {
  test(`C-02 console at ${vp}: sideways scroll and menu`, async ({ browser }) => {
    test.setTimeout(600000);
    const ctx = await browser.newContext({ viewport: VIEWPORTS[vp], isMobile: vp === 'mobile', hasTouch: true });
    const page = await ctx.newPage();
    await ceLogin(page, 'marina.owner');
    const over = [];
    for (const r of ROUTES) {
      await page.goto(CE + r); await page.waitForLoadState('networkidle', { timeout: 60000 }).catch(() => {});
      await page.waitForTimeout(500);
      const o = await overflow(page);
      if (o.over) { over.push({ route: r, sw: o.scrollWidth, culprits: o.culprits }); await shot(page, `C-02-${vp}-${r.slice(1)}`, false); }
    }
    // The menu button opens the navigation on small screens.
    const menu = page.getByRole('button', { name: 'Open menu' });
    let menuWorks = false;
    if (await menu.isVisible()) {
      await menu.click(); await page.waitForTimeout(500);
      menuWorks = await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Clients' }).isVisible();
      await shot(page, `C-02-${vp}-menu-open`, false);
    }
    observe('ux', over.length ? 'bug' : 'pass', `Console at ${vp}: ${over.length} of ${ROUTES.length} pages scroll sideways`, { over });
    observe('ux', menuWorks ? 'pass' : 'bug', `Console at ${vp}: menu button opens navigation`, { menuWorks });
    await ctx.close();
    expect.soft(over.map((o) => o.route)).toEqual([]);
  });
}
