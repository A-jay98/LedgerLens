// M1 gate: drives the real server in a real browser. Started by run.sh.
import { createRequire } from 'node:module';
import fs from 'node:fs';
import path from 'node:path';
const require = createRequire(import.meta.url);
const { chromium } = require('playwright');

const BASE = process.env.E2E_BASE, FX = process.env.E2E_FIXTURES, SHOTS = process.env.E2E_SHOTS;
const launch = process.env.PLAYWRIGHT_CHROMIUM ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM } : {};
const SIZES = { 1280: { width: 1280, height: 900 }, 390: { width: 390, height: 844 } };
const problems = []; // console errors and failed API calls the run saw
let failed = 0;

function ok(cond, msg) {
  if (cond) console.log('  ok  ', msg);
  else { failed++; console.log('  FAIL', msg); }
}

async function newUser(browser, scheme = 'light', size = 1280) {
  const ctx = await browser.newContext({ viewport: SIZES[size], colorScheme: scheme, deviceScaleFactor: 1 });
  const page = await ctx.newPage();
  page.on('console', (m) => m.type() === 'error' && problems.push(`console: ${m.text()}`));
  page.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`));
  page.on('response', (r) => {
    // 401 before sign-in and 404 for "no such thing yet" are expected noise.
    if (r.status() >= 400 && r.url().includes('/api/')) problems.push(`${r.status()} ${new URL(r.url()).pathname}`);
  });
  return { ctx, page };
}

async function signIn(page, who) {
  await page.goto(BASE + '/login');
  await page.getByRole('link', { name: /sign in/i }).or(page.getByRole('button', { name: /sign in/i })).first().click();
  await page.locator(`#as-${who}`).click();
  await page.waitForURL((u) => u.origin === new URL(BASE).origin && !u.pathname.startsWith('/api/'));
  await page.waitForLoadState('networkidle');
}

// shot saves <name>-<width>-<scheme>.png at the page's current size.
async function shot(page, name, { full = true } = {}) {
  const v = page.viewportSize();
  const scheme = await page.evaluate(() => (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'));
  fs.mkdirSync(SHOTS, { recursive: true });
  await page.screenshot({ path: path.join(SHOTS, `${name}-${v.width}-${scheme}.png`), fullPage: full });
}

const main = async () => {
  const browser = await chromium.launch(launch);
  const admin = await newUser(browser);
  const p = admin.page;

  console.log('sign-in and household');
  await p.goto(BASE + '/');
  await p.waitForLoadState('networkidle');
  ok(/Sign in/i.test(await p.innerText('body')), 'signed-out visitor sees the sign-in page');
  await signIn(p, 'admin');
  ok(await p.getByText('Set up your household').isVisible(), 'first admin is asked to set up the household');
  await p.getByLabel('Household name').fill('Test Household');
  await p.getByRole('button', { name: 'Create household' }).click();
  await p.getByText('Two steps to your first month').waitFor();
  ok(true, 'household created and Home shows the first-run steps');
  await shot(p, 'home-first-run');

  await browser.close();
  console.log(problems.length ? 'problems seen:\n' + [...new Set(problems)].join('\n') : 'no console or API problems');
  process.exit(failed ? 1 : 0);
};
main().catch((e) => { console.error(e); process.exit(1); });
