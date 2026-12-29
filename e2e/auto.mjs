// Categories the app files by itself: the Review "Filed for you" list, Keep, correcting a merchant, and the Home line. Run with E2E_SCRIPT=auto.mjs bash e2e/run.sh (needs psql).
import { createRequire } from 'node:module';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
const require = createRequire(import.meta.url);
// PLAYWRIGHT_MODULE is set by the e2e dev shell; elsewhere a global `playwright` is used.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE ?? 'playwright');

const BASE = process.env.E2E_BASE, FX = process.env.E2E_FIXTURES, SHOTS = process.env.E2E_SHOTS;
const launch = process.env.PLAYWRIGHT_CHROMIUM ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM } : {};
launch.args = ['--no-sandbox']; // CI containers and root shells have no user namespaces for it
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
  page.on('console', (m) => m.type() === 'error' && !m.location().url.endsWith('favicon.ico') && problems.push(`console: ${m.text()} ${m.location().url}`));
  page.on('pageerror', (e) => problems.push(`pageerror on ${page.url()}: ${e.message}`));
  page.on('response', (r) => {
    // 401 before sign-in and 404 for "no such thing yet" are expected noise.
    if (r.status() >= 400 && r.url().includes('/api/')) problems.push(`${r.status()} ${new URL(r.url()).pathname}`);
  });
  // The contract omits absent fields and sends [] for empty lists; a null means the
  // server forgot to initialise a slice, and the web app reads those without a guard.
  page.on('response', async (r) => {
    if (!r.url().includes('/api/') || !(r.headers()['content-type'] ?? '').includes('json')) return;
    try {
      const walk = (v, at) => {
        if (v === null) problems.push(`null in ${new URL(r.url()).pathname} at ${at}`);
        else if (typeof v === 'object') Object.entries(v).forEach(([k, x]) => walk(x, `${at}.${k}`));
      };
      walk(JSON.parse(await r.text()), '');
    } catch {
      /* redirects and aborted requests have no body */
    }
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

async function api(page, p) {
  const res = await page.request.get(BASE + '/api' + p);
  if (!res.ok()) throw new Error(`GET ${p}: ${res.status()}`);
  return res.json();
}

// upload sends a fixture through the file picker and waits for the verdict.
async function upload(page, name) {
  await page.goto(BASE + '/statements');
  await page.setInputFiles('input[type=file]', path.join(FX, name));
  await page.getByText('Balanced to the cent and imported.').first().waitFor({ timeout: 30000 });
}


const psql = (sql) => execFileSync('psql', ['-h', process.env.E2E_WORK, '-U', 'postgres', '-d', 'ledgerlens', '-qtA', '-c', sql]).toString().trim();
const shotAs = async (page, name, size) => { await page.setViewportSize(SIZES[size]); await shot(page, name, { full: true }); };

async function main() {
  const browser = await chromium.launch(launch);
  const a = await newUser(browser);
  const p = a.page;
  await signIn(p, 'admin');
  await p.getByLabel('Household name').fill('Test Household');
  await p.getByRole('button', { name: 'Create household' }).click();
  await p.getByText('Two steps to your first month').waitFor();
  await p.goto(BASE + '/household');
  await p.getByRole('button', { name: 'Add account' }).click();
  const d = p.getByRole('dialog');
  await d.getByLabel('Name', { exact: true }).first().fill('Test Amex');
  await d.getByRole('button', { name: 'Credit card' }).click();
  await d.getByLabel('Institution').fill('American Express');
  await d.getByLabel('Last 4 digits').first().fill('3456');
  await d.getByLabel('Name on statement').fill('CARDMEMBER ONE');
  await d.getByRole('button', { name: 'Add account' }).click();
  await p.getByText('Test Amex').first().waitFor();
  await upload(p, 'amex-2026-10.pdf');
  await upload(p, 'amex-2026-11.pdf');

  console.log('suggestions arrive for merchants');
  const dining = psql("SELECT id FROM category WHERE key = 'food.dining_out' LIMIT 1");
  const groceries = psql("SELECT id FROM category WHERE key = 'food.groceries' LIMIT 1");
  psql("UPDATE merchant SET suggested_category_id = '" + dining + "', suggested_confidence = 0.95, suggested_at = now() WHERE suggested_at IS NULL");
  // Changing a setting re-runs the categorise step for the household.
  const put = (key, value) => p.request.put(BASE + '/api/admin/settings/' + key, { data: { value } });
  ok((await put('categorise.auto_accept_at', 91)).ok(), 'setting saved');
  await p.waitForTimeout(4000);
  const filed = await api(p, '/transactions?auto=true&limit=200');
  ok(filed.count > 0, 'confident suggestions were filed by themselves: ' + filed.count);

  console.log('filed for you');
  await p.setViewportSize(SIZES[1280]);
  await p.goto(BASE + '/');
  await p.waitForLoadState('networkidle');
  await shot(p, 'auto-home');
  ok(await p.getByText(/of it was filed for you/).count() > 0, 'Home says how much was filed for you');
  await p.goto(BASE + '/review?view=auto');
  await p.getByText('Confident suggestions the app filed').waitFor();
  await shot(p, 'auto-list');
  console.log('  merchants:', filed.transactions.map((t) => t.merchant + ' ' + t.categorySource + ' ' + t.review).join(' | '));
  const before = filed.count;
  await p.getByRole('button', { name: /^Keep (?!all)/ }).first().click();
  await p.waitForTimeout(1500);
  const after = await api(p, '/transactions?auto=true&limit=200');
  console.log('  after:', after.transactions.map((t) => t.merchant + ' ' + t.categorySource + ' ' + t.review).join(' | '));
  ok(after.count < before, 'Keep removes the row from the list: ' + before + ' -> ' + after.count);

  console.log('correcting one');
  await p.locator('li button').filter({ hasText: 'Filed for you' }).first().click();
  const sheet = p.getByRole('dialog');
  await sheet.waitFor();
  ok(await sheet.getByRole('checkbox', { name: /Always use this/ }).isChecked(), 'the merchant is remembered by default');
  await shot(p, 'auto-correct');
  await p.setViewportSize(SIZES[390]);
  await p.goto(BASE + '/review?view=auto');
  await p.waitForLoadState('networkidle');
  await shot(p, 'auto-list');

  await browser.close();
  console.log(problems.length ? 'problems:\n' + problems.join('\n') : 'no console or API problems');
  if (failed || problems.length) process.exit(1);
}
main().catch((e) => { console.error(e); process.exit(1); });
