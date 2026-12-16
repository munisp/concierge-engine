// Concierge Engine + LiveryOS browser audit (2026-12-16). Runs against the dev deployment.
// Run: NODE_PATH=~/Documents/ProspectFlow/node_modules ~/Documents/ProspectFlow/node_modules/.bin/playwright test -c tests/e2e-audit
const { defineConfig, devices } = require('@playwright/test');
const path = require('path');
const EVID = path.join(__dirname, '..', '..', 'qa-reports', 'evidence');
module.exports = defineConfig({
  testDir: __dirname,
  outputDir: path.join(EVID, 'playwright-output'),
  timeout: 240000,
  expect: { timeout: 20000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list'], ['json', { outputFile: path.join(EVID, 'results.json') }]],
  use: {
    baseURL: 'https://concierge.newfire.app',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'retain-on-failure',
    viewport: { width: 1440, height: 900 },
    actionTimeout: 30000,
    navigationTimeout: 90000,
    launchOptions: process.env.E2E_RESOLVE ? { args: [`--host-resolver-rules=MAP *.newfire.app ${process.env.E2E_RESOLVE}`] } : {},
  },
  projects: [
    { name: 'chromium', use: { browserName: 'chromium' } },
  ],
});
