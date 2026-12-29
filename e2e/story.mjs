// The monthly story, played in a real browser against the real server: one person, two people, a missing statement. Run with E2E_SCRIPT=story.mjs bash e2e/run.sh (needs psql).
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
  page.on('console', (m) => m.type() === 'error' && problems.push(`console: ${m.text()} ${m.location().url}`));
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

  console.log('one person: the whole story, phone and desktop');
  const play = async (page, prefix, size, guess) => {
    await page.setViewportSize(SIZES[size]);
    await page.goto(BASE + '/');
    await page.waitForLoadState('networkidle');
    await shot(page, `${prefix}-home-card`);
    await page.getByRole('link', { name: /is ready/ }).click();
    await page.getByText(/How much did .* cost\?/).waitFor();
    await shot(page, `${prefix}-1-guess`);
    await page.getByLabel('Your guess in dollars').fill(guess);
    await page.getByRole('button', { name: 'Lock it in' }).click();
    await page.getByRole('button', { name: 'Next' }).waitFor();
    await shot(page, `${prefix}-2-reveal`);
    await page.getByRole('button', { name: 'Next' }).click();
    await shot(page, `${prefix}-3-change`);
    await page.getByRole('button', { name: 'Next' }).click();
    await page.getByText(/Pick a dare/).waitFor();
    await shot(page, `${prefix}-4-dare`);
    await page.getByRole('button', { name: /Spend under|Keep|under \$/ }).first().click();
    await page.getByText(/earned a badge|is wrapped/).waitFor();
    await shot(page, `${prefix}-5-done`);
  };
  const noScroll = async (page) => ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'no sideways scroll at ' + page.viewportSize().width);
  await play(p, 'story-solo', 390, '230');
  await noScroll(p);
  const solo = await api(p, '/story?month=2026-11');
  ok(solo.status === 'finished' && solo.verdict === 'pending' && solo.others.length === 0, 'one-person story finished without a rival');
  await p.goto(BASE + '/goals');
  await p.waitForLoadState('networkidle');
  await shot(p, 'story-goals-dares');
  ok(!(await p.getByRole('link', { name: /is ready/ }).count()), 'no card once the story is finished');

  console.log('two people');
  const b = await newUser(browser);
  await signIn(b.page, 'partner');
  await p.goto(BASE + '/admin/users');
  await p.getByRole('button', { name: 'Add to household' }).click();
  await p.getByRole('dialog').getByRole('button', { name: 'Add to household' }).click();
  await p.getByText('member', { exact: true }).waitFor();
  const bp = b.page;
  await bp.goto(BASE + '/story/2026-10');
  await bp.getByLabel('Your guess in dollars').fill('380');
  await bp.getByRole('button', { name: 'Lock it in' }).click();
  await bp.getByRole('button', { name: 'Next' }).waitFor();
  await p.goto(BASE + '/story/2026-10');
  await p.getByText(/has guessed|have not guessed|has not guessed/).first().waitFor();
  const hidden = await api(p, '/story?month=2026-10');
  ok(hidden.actualCents === undefined && hidden.others[0].guessCents === undefined, 'partner guess and actual are hidden before I guess');
  await p.setViewportSize(SIZES[390]);
  await shot(p, 'story-pair-1-guess-waiting');
  await p.getByLabel('Your guess in dollars').fill('420');
  await p.getByRole('button', { name: 'Lock it in' }).click();
  await p.getByRole('button', { name: 'Next' }).waitFor();
  await shot(p, 'story-pair-2-reveal');
  await p.setViewportSize(SIZES[1280]);
  await shot(p, 'story-pair-2-reveal');
  const both = await api(p, '/story?month=2026-10');
  ok(['decided', 'tie', 'unsure'].includes(both.verdict) && both.others[0].guessCents === 38000, 'two guesses give a verdict: ' + both.verdict);
  await p.getByRole('button', { name: 'Next' }).click();
  await shot(p, 'story-pair-3-change');
  await p.getByRole('button', { name: 'Next' }).click();
  await shot(p, 'story-pair-4-dare');

  console.log('missing statement');
  psql("UPDATE import SET period_end = '2026-11-15' WHERE period_end = '2026-11-30'");
  await p.goto(BASE + '/story/2026-11');
  await p.getByText('is not finished yet').waitFor();
  const nr = await api(p, '/story?month=2026-11');
  ok(nr.status === 'not_ready' && nr.actualCents === undefined, 'incomplete month: not ready, no numbers');
  await shot(p, 'story-not-ready-1280');
  await p.setViewportSize(SIZES[390]);
  await shot(p, 'story-not-ready-390');

  await browser.close();
  console.log(problems.length ? 'problems:\n' + problems.join('\n') : 'no console or API problems');
  if (failed || problems.length) process.exit(1);
}
main().catch((e) => { console.error(e); process.exit(1); });
