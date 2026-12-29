// M1 gate: drives the real server in a real browser. Started by run.sh.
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

const ROUTES = ['', 'flow', 'trends', 'bills', 'goals', 'transactions', 'statements', 'review', 'orders', 'household', 'profile', 'admin', 'admin/llm', 'admin/telemetry', 'admin/settings', 'admin/logs', 'admin/users'];

// tour visits every screen in both colour schemes and both widths: a screenshot
// each, and at phone width a check that nothing makes the page scroll sideways.
async function tour(browser, who) {
  for (const size of [1280, 390]) {
    for (const scheme of ['light', 'dark']) {
      const { ctx, page } = await newUser(browser, scheme, size);
      await signIn(page, who);
      for (const r of ROUTES) {
        await page.goto(BASE + '/' + r);
        await page.waitForLoadState('networkidle');
        await page.waitForTimeout(250);
        await shot(page, 'tour-' + (r.replace('/', '-') || 'home'));
        const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        if (size === 390) ok(over <= 0, `/${r} fits 390 px wide (${over}px over)`);
      }
      await ctx.close();
    }
  }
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

  console.log('account');
  await p.goto(BASE + '/household');
  await p.getByRole('button', { name: 'Add account' }).click();
  const d = p.getByRole('dialog');
  await d.getByLabel('Name', { exact: true }).first().fill('Test Amex');
  await d.getByRole('button', { name: 'Credit card' }).click();
  await d.getByLabel('Institution').fill('American Express'); // the parser says "American Express Canada"
  await d.getByLabel('Last 4 digits').first().fill('3456');
  await d.getByLabel('Name on statement').fill('CARDMEMBER ONE');
  await d.getByRole('button', { name: 'Add account' }).click();
  await p.getByText('Test Amex').first().waitFor();
  await shot(p, 'household-accounts');

  console.log('statements: October, then November');
  await p.goto(BASE + '/statements');
  await shot(p, 'statements-empty');
  await upload(p, 'amex-2026-10.pdf');
  ok(true, 'October balanced and was filed under the account by institution and last 4');
  await p.getByText('5 transactions need a category').waitFor();
  await upload(p, 'amex-2026-11.pdf');
  await p.goto(BASE + '/statements');
  await shot(p, 'statements-two-imports');
  const reply = p.waitForResponse((r) => r.request().method() === 'POST' && /\/api\/(uploads|imports)/.test(r.url()));
  await p.setInputFiles('input[type=file]', path.join(FX, 'amex-2026-10.pdf'));
  await reply; // the server has answered the second upload; the parse job would follow
  await p.waitForTimeout(3000);
  const imports = await api(p, '/imports');
  ok(imports.imports.length === 2, 're-uploading the same file adds no import (' + imports.imports.length + ')');

  console.log('review: give Netflix a category and a rule');
  await p.goto(BASE + '/review');
  await p.getByText('10 transactions need a look').waitFor();
  await shot(p, 'review');
  await p.getByText('Netflix.com').first().click();
  const sheet = p.getByRole('dialog');
  await shot(p, 'review-sheet', { full: false });
  await sheet.getByRole('button', { name: 'Subscriptions' }).click();
  await sheet.getByRole('button', { name: 'Streaming' }).click();
  ok(await sheet.getByLabel(/Always use this/).isChecked(), '"Always use this" is on by default');
  await sheet.getByRole('button', { name: 'Save and next' }).click();
  await p.getByText('8 transactions need a look').waitFor();
  ok(true, 'the rule covered both months: 10 to 8 in Review');
  await sheet.getByRole('button', { name: 'Cancel' }).click();

  console.log('goals: a cap on Subscriptions');
  await p.goto(BASE + '/goals');
  await p.getByRole('button', { name: 'Add a cap' }).click();
  const g = p.getByRole('dialog');
  await g.getByRole('button', { name: /^Subscriptions/ }).click();
  await g.getByRole('button', { name: 'All Subscriptions' }).click();
  await g.getByLabel('Monthly cap ($)').fill('20');
  await g.getByRole('button', { name: 'Add goal' }).click();
  await p.getByRole('button', { name: /Subscriptions.*\$17 of \$20/ }).waitFor();
  ok(true, 'the cap ring reads $17 of $20');

  console.log('the same totals on every screen');
  const month = '2026-11';
  const home = await api(p, '/insights/home?month=' + month);
  const flow = await api(p, '/insights/flow?month=' + month);
  const trends = await api(p, '/insights/trends?months=6');
  const nov = trends.months.find((m) => m.month === month);
  const list = await api(p, `/transactions?from=${month}-01&to=${month}-30`);
  ok(home.out.cents === 23739, `Home out is $237.39 (${home.out.cents})`);
  ok(flow.spentCents === home.out.cents && nov.outCents === home.out.cents, 'Flow and Trends agree with Home');
  ok(home.categories.reduce((a, c) => a + c.cents, 0) === home.out.cents, 'Home categories add up to out');
  ok(list.sumCents === -home.out.cents, `Transactions total ignores the card payment (${list.sumCents})`);
  const oct = trends.months.find((m) => m.month === '2026-10');
  ok(oct.outCents === 39736, 'October is net of its refund: $397.36');
  await p.goto(BASE + '/');
  await p.getByText('November 2026').waitFor();
  ok((await p.innerText('main')).includes('$237'), 'Home shows $237');
  await p.goto(BASE + '/flow');
  await p.getByText('Out $237').waitFor();
  ok(true, 'Flow shows Out $237');
  await p.goto(BASE + `/transactions?month=${month}`);
  await p.getByText(/6 transactions/).waitFor();
  ok((await p.getByRole('status').first().innerText()).includes('$237.39'), 'Transactions shows $237.39');

  console.log('online orders: split a charge by hand, then undo it');
  const cats = (await api(p, '/categories')).categories;
  const groceries = cats.find((c) => /grocer/i.test(c.name))?.id;
  const household = cats.find((c) => c.kind === 'spend' && c.id !== groceries && !/grocer/i.test(c.name))?.id;
  const grocery = (await api(p, '/transactions?from=2026-11-01&to=2026-11-30')).transactions.find((t) => /GROCERY MART/i.test(t.description));
  ok(!!grocery && !!groceries, 'found the November grocery charge and a Groceries category');
  await p.goto(BASE + '/transactions?month=2026-11');
  await p.getByRole('button', { name: new RegExp(grocery.merchant, 'i') }).first().click();
  await p.getByRole('dialog').getByRole('link', { name: 'Split by order…' }).click();
  await p.getByText('What was in it').waitFor();
  const fill = async (page) => {
    const d = page.getByRole('dialog');
    await d.getByLabel('Item 1 name').fill('Milk and eggs');
    await d.getByLabel('Item 1 amount').fill('40.00');
    await d.getByLabel('Item 1 category').selectOption(groceries);
    await d.getByLabel('Item 2 name').fill('Dish soap');
    await d.getByLabel('Item 2 amount').fill('50.00');
    await d.getByLabel('Item 2 category').selectOption(household);
  };
  await fill(p);
  ok(/\$8\.20 of shipping, tax or fees/.test(await p.getByRole('dialog').getByRole('status').innerText()), 'the sheet says $8.20 is spread over the items');
  await shot(p, 'orders-sheet', { full: false });
  const phone = await newUser(browser, 'light', 390);
  await signIn(phone.page, 'admin');
  await phone.page.goto(BASE + '/orders?txn=' + grocery.id);
  await phone.page.getByText('What was in it').waitFor();
  await fill(phone.page);
  await shot(phone.page, 'orders-sheet', { full: false });
  await phone.ctx.close();
  await p.getByRole('button', { name: 'Split charge' }).click();
  await p.getByRole('dialog').waitFor({ state: 'hidden' });
  let split = (await api(p, '/transactions/' + grocery.id));
  ok(split.splits.length === 2 && split.splits.reduce((a, x) => a + x.amountCents, 0) === grocery.amountCents, 'two parts that add up to the charge to the cent');
  ok(split.splits.every((x) => x.source === 'order' && x.categoryId), 'parts are from the order and have categories');
  ok((await api(p, '/insights/home?month=' + month)).out.cents === home.out.cents, 'splitting changes no total');
  await p.goto(BASE + '/orders');
  await p.getByRole('button', { name: 'Split', exact: true }).click();
  await p.getByRole('button', { name: new RegExp(grocery.merchant, 'i') }).click();
  await shot(p, 'orders-done', { full: false });
  await p.getByRole('button', { name: 'Remove order' }).click();
  await p.getByRole('dialog').waitFor({ state: 'hidden' });
  split = await api(p, '/transactions/' + grocery.id);
  ok(split.splits.length === 0 && split.amountCents === grocery.amountCents, 'removing the order puts the charge back');
  await p.goto(BASE + '/orders');
  await p.getByRole('heading', { name: 'Online orders' }).waitFor();
  await shot(p, 'orders-page');

  console.log('a photo of a receipt splits its charge, asking only what is unclear');
  const line = (l, r) => l.padEnd(26) + r.padStart(8);
  const paper = await browser.newPage({ viewport: { width: 700, height: 1000 }, deviceScaleFactor: 2 });
  await paper.setContent(`<body style="margin:0;background:#555"><pre style="font:700 22px/30px monospace;margin:50px 90px;padding:40px 24px;background:#fafafa;color:#333;transform:rotate(1.5deg)">${[
    '        COSTCO WHOLESALE', '        Exampletown #999', '',
    line('  60357 MIXED PEPPER', '27.99  '), line('1234567 KS PAPER TWL', '23.99 G'), line('1757575 TPD/1234567', '5.00-G'),
    line('  30669 ORG SPINACH', '15.98  '), line(' 512515 QUORBLE SET', '32.55 G'), '',
    line('        SUBTOTAL', '95.51  '), line('             TAX', '2.69  '), line('      **** TOTAL', '98.20  '), '',
    grocery.postedOn.replaceAll('-', '/') + ' 14:02', line('MasterCard', '98.20  '), '(G)GST 5%  2.69', '        THANK YOU'].join('\n')}</pre>`);
  const photo = path.join(process.env.E2E_WORK, 'receipt.jpg');
  await paper.screenshot({ path: photo, type: 'jpeg', quality: 80 });
  await paper.close();
  const cam = await newUser(browser, 'light', 390);
  await signIn(cam.page, 'admin');
  await cam.page.goto(BASE + '/transactions?month=2026-11');
  await cam.page.getByRole('button', { name: new RegExp(grocery.merchant, 'i') }).first().click();
  await cam.page.getByRole('dialog').getByRole('button', { name: /Add the receipt/ }).waitFor();
  await shot(cam.page, 'receipt-0-add', { full: false });
  await cam.page.getByLabel('Receipt photo or PDF').setInputFiles(photo);
  await cam.page.getByRole('region', { name: 'To check' }).waitFor({ timeout: 60000 });
  await cam.page.getByRole('img', { name: /QUORBLE/ }).waitFor();
  ok((await cam.page.getByRole('region', { name: 'To check' }).getByRole('img').count()) === 1, 'only the one unknown item is asked about');
  ok(await cam.page.getByRole('button', { name: 'Looks right' }).isDisabled(), 'and nothing is saved before it is answered');
  await cam.page.waitForLoadState('networkidle');
  await shot(cam.page, 'receipt-1-check');
  await cam.page.getByRole('button', { name: 'What is it?' }).click();
  await shot(cam.page, 'receipt-2-pick', { full: false });
  await cam.page.getByRole('dialog').getByRole('button', { name: 'Shopping', exact: true }).click();
  await cam.page.getByRole('dialog').getByRole('button', { name: 'Clothing', exact: true }).click();
  await cam.page.getByRole('button', { name: 'Looks right' }).click();
  await cam.page.getByText('All split').waitFor();
  await shot(cam.page, 'receipt-3-done');
  split = await api(p, '/transactions/' + grocery.id);
  ok(split.splits.length === 3 && split.splits.reduce((a, x) => a + x.amountCents, 0) === grocery.amountCents, 'three categories that add up to the charge to the cent');
  await cam.page.getByRole('button', { name: 'Remove this receipt' }).click();
  await cam.page.getByRole('button', { name: /undo the split/ }).click();
  await cam.page.waitForURL(BASE + '/');
  ok((await api(p, '/transactions/' + grocery.id)).splits.length === 0, 'removing the receipt puts the charge back');
  await cam.page.getByRole('button', { name: 'Add', exact: true }).click();
  await cam.page.getByLabel('Receipt photo or PDF').setInputFiles(photo);
  await cam.page.getByText('Is this its charge?').waitFor({ timeout: 60000 });
  ok(await cam.page.getByRole('region', { name: 'To check' }).count() === 0, 'the same receipt from Home: the item is remembered, and only the oddly named charge is asked about');
  await shot(cam.page, 'receipt-4-charge');
  await cam.page.getByRole('button', { name: 'Yes, split it' }).click();
  await cam.page.getByText('All split').waitFor();
  await cam.page.getByRole('button', { name: 'Remove this receipt' }).click();
  await cam.page.getByRole('button', { name: /undo the split/ }).click();
  await cam.page.waitForURL(BASE + '/');
  await cam.ctx.close();

  console.log('an unbalanced statement is held and changes nothing');
  await p.goto(BASE + '/statements');
  await p.setInputFiles('input[type=file]', path.join(FX, 'amex-2026-12-unbalanced.pdf'));
  await p.getByText(/Does not add up|doesn.t balance|Held/i).first().waitFor({ timeout: 20000 });
  await shot(p, 'statements-unbalanced');
  const after = await api(p, '/insights/home?month=' + month);
  const all = await api(p, '/transactions');
  ok(after.out.cents === home.out.cents, 'Home is unchanged');
  ok(all.count === 11, `no transaction from the held file (${all.count} in the ledger)`);
  const held = (await api(p, '/imports')).imports.find((i) => i.status !== 'committed' && i.status !== 'imported');
  ok(!!held, 'the import is listed with a non-committed status: ' + held?.status);
  await p.goto(BASE + '/statements/' + held.id);
  await p.getByText('The balance check').waitFor();
  await shot(p, 'import-unbalanced');
  ok((await p.innerText('main')).includes('Off by'), 'the import page shows what it is off by');

  console.log('M2/M3: OFX, CSV mapping, phone token, card payment, transfer, Bills');
  const post = (url, body) => p.evaluate(async ([u, b]) => {
    const r = await fetch('/api' + u, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, [url, body]);
  const me = (await api(p, '/persons')).persons[0];
  const addAccount = async (name, kind, last4) => {
    const r = await post('/accounts', { name, institution: 'Example Credit Union', kind, last4, holders: [{ personId: me.id, role: 'primary' }] });
    ok(r.status === 201, `account ${name} created (${r.status})`);
    return r.body;
  };
  const cheq = await addAccount('Test Chequing', 'chequing', '1122');
  const sav = await addAccount('Test Savings', 'savings', '1133');
  const union = await addAccount('Test Union', 'chequing', '9999');
  const sendFile = (name) => p.evaluate(async ([n, body]) => {
    const r = await fetch('/api/uploads?filename=' + n, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, [name, fs.readFileSync(path.join(FX, name), 'utf8')]);
  const settle = async (id, want) => {
    for (let i = 0; i < 60; i++) {
      const im = (await api(p, '/imports/' + id)).import;
      if (im.status === want || ['failed', 'unbalanced'].includes(im.status)) return im;
      if (im.status === 'needs_input' && want === 'committed' && !im.detail.includes('opening')) return im;
      await p.waitForTimeout(500);
    }
    return (await api(p, '/imports/' + id)).import;
  };
  const o1 = await sendFile('chequing-2026-11.ofx');
  const o2 = await sendFile('savings-2026-11.ofx');
  ok(o1.status === 202 && o2.status === 202, 'OFX files accepted');
  // OFX prints only the closing balance, so a first import asks for the opening one.
  for (const o of [o1, o2]) {
    const held = await settle(o.body.id, 'needs_input');
    ok(held.status === 'needs_input' && /opening/i.test(held.detail), 'a first OFX import asks for the opening balance');
    ok((await post(`/imports/${o.body.id}/resolve`, { openingCents: 0 })).status < 300, 'opening balance given');
  }
  const i1 = await settle(o1.body.id, 'committed'), i2 = await settle(o2.body.id, 'committed');
  ok(i1.status === 'committed' && i1.accountId === cheq.id, `chequing OFX balanced and filed by account number (${i1.status}: ${i1.detail})`);
  ok(i2.status === 'committed' && i2.accountId === sav.id, `savings OFX balanced and filed by account number (${i2.status}: ${i2.detail})`);

  // The after-import job (categorise, links, recurring) runs a moment after the commit.
  let novTxns, homeNov;
  for (let i = 0; i < 40; i++) {
    novTxns = await api(p, `/transactions?from=2026-11-01&to=2026-11-30`);
    homeNov = await api(p, '/insights/home?month=' + month);
    if (novTxns.transactions.some((t) => t.kind === 'transfer') && homeNov.out.cents === 23739) break;
    await p.waitForTimeout(500);
  }
  const kindOf = (re) => novTxns.transactions.find((t) => re.test(t.description ?? ''))?.kind;
  ok(kindOf(/AMEX PAYMENT/) === 'card_payment', `the Amex payment from chequing is a card payment (${kindOf(/AMEX PAYMENT/)})`);
  ok(kindOf(/TRANSFER TO SAVINGS/) === 'transfer', `the move to savings is a transfer (${kindOf(/TRANSFER TO SAVINGS/)})`);
  ok(homeNov.out.cents === 23739, `card payment and transfer do not count as spending (${homeNov.out.cents})`);

  // CSV with no mapping yet: held for input, then mapped once by the person.
  const csvText = fs.readFileSync(path.join(FX, 'union-2026.csv'), 'utf8');
  const up = await p.evaluate(async ([b, acc]) => {
    const r = await fetch('/api/uploads?filename=union-2026.csv&accountId=' + acc, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: b });
    return { status: r.status, body: await r.json() };
  }, [csvText, union.id]);
  const c1 = await settle(up.body.id, 'needs_input');
  ok(c1.status === 'needs_input', `an unmapped CSV waits for a mapping (${c1.status})`);
  const guess = (await api(p, '/imports/' + up.body.id)).csv?.guess;
  ok(guess && guess.descriptionColumn === 1, 'the mapping form is pre-filled from the header names');
  const rs = await post(`/imports/${up.body.id}/resolve`, { csvProfile: { hasHeader: true, dateColumn: 0, descriptionColumn: 1, amountColumn: 2, balanceColumn: 3, dateFormat: '2006-1-2' } });
  ok(rs.status < 300, `mapping saved (${rs.status})`);
  const c2 = await settle(up.body.id, 'committed');
  ok(c2.status === 'committed', `CSV balanced from its running balance column (${c2.status}, off by ${c2.diffCents})`);

  // Bills: three monthly gym charges form a series.
  const bills = await api(p, '/insights/bills');
  const gym = bills.series.find((s) => /gym/i.test(s.name));
  ok(!!gym && gym.cadence === 'monthly' && gym.amountCents === 4500, `Bills finds the monthly gym charge (${gym?.cadence} ${gym?.amountCents})`);

  // Phone upload: a device token can upload and nothing else; revoking stops it.
  const tk = await post('/me/device-tokens', { name: 'e2e phone', scopes: ['capture'] });
  ok(tk.status === 201 && /^llt_/.test(tk.body.secret), 'device token minted, secret shown once');
  const curl = (args) => execFileSync('curl', ['-s', '-o', '/dev/null', '-w', '%{http_code}', ...args]).toString();
  const withTok = (t) => ['-H', 'Authorization: Bearer ' + t];
  const stmt = path.join(FX, 'amex-2026-12-unbalanced.pdf');
  ok(curl(['-X', 'GET', ...withTok(tk.body.secret), BASE + '/api/transactions']) === '403', 'the token is refused everywhere but uploads');
  ok(curl(['-X', 'POST', '--data-binary', '@' + stmt, '-H', 'Content-Type: application/octet-stream', ...withTok('llt_bogus'), BASE + '/api/uploads?filename=x.pdf']) === '401', 'a wrong token is 401');
  const viaPhone = curl(['-X', 'POST', '--data-binary', '@' + stmt, '-H', 'Content-Type: application/octet-stream', ...withTok(tk.body.secret), BASE + '/api/uploads?filename=phone.pdf']);
  ok(viaPhone === '202', `upload with the token is accepted (${viaPhone})`);
  const revoked = await p.evaluate(async (id) => (await fetch('/api/me/device-tokens/' + id, { method: 'DELETE' })).status, tk.body.token.id);
  ok(revoked === 204, 'token revoked');
  ok(curl(['-X', 'POST', '--data-binary', '@' + stmt, '-H', 'Content-Type: application/octet-stream', ...withTok(tk.body.secret), BASE + '/api/uploads?filename=phone.pdf']) === '401', 'a revoked token is 401');

  console.log('every screen, light and dark, 1280 and 390');
  await tour(browser, 'admin');

  console.log('simpler Home: the Add menu and a quick question, light and dark, 1280 and 390');
  for (const size of [1280, 390]) {
    for (const scheme of ['light', 'dark']) {
      const { ctx, page } = await newUser(browser, scheme, size);
      await signIn(page, 'admin');
      await page.goto(BASE + '/');
      await page.waitForLoadState('networkidle');
      await page.getByRole('heading', { name: /In focus|Fully in focus/ }).waitFor();
      await shot(page, 'home-simple', { full: false });
      const q = page.getByRole('heading', { name: /^What was/ });
      if (size === 1280 && scheme === 'light') ok(await q.isVisible(), 'Home asks a quick question');
      if (await q.isVisible()) await q.scrollIntoViewIfNeeded();
      await shot(page, 'home-simple-full');
      await page.getByRole('button', { name: 'Add', exact: true }).click();
      await page.getByRole('dialog').waitFor();
      await shot(page, 'add-menu', { full: false });
      await ctx.close();
    }
  }

  console.log('second user: pending, then added by the admin');
  const partner = await newUser(browser);
  await signIn(partner.page, 'partner');
  ok(await partner.page.getByText(/waiting|pending|added/i).first().isVisible(), 'partner sees a waiting screen, not data');
  await shot(partner.page, 'partner-pending');
  const denied = await partner.page.request.get(BASE + '/api/transactions');
  ok(denied.status() === 403, `a pending user is refused the ledger (${denied.status()})`);
  await p.goto(BASE + '/admin/users');
  await p.getByRole('button', { name: 'Add to household' }).click();
  await p.getByRole('dialog').getByRole('button', { name: 'Add to household' }).click();
  await p.getByText('member', { exact: true }).waitFor();
  await partner.page.goto(BASE + '/');
  await partner.page.getByText('November 2026').waitFor();
  ok((await partner.page.innerText('main')).includes('$237'), 'partner sees the same Home as the admin');
  const theirs = await partner.page.request.get(BASE + '/api/insights/home?month=' + month).then((r) => r.json());
  ok(theirs.out.cents === home.out.cents, 'and the same numbers from the API');
  const adm = await partner.page.request.get(BASE + '/api/admin/users');
  ok(adm.status() === 403, `a member is refused the admin API (${adm.status()})`);
  await shot(partner.page, 'partner-home');

  console.log('places: name an unrecognised descriptor, then group a second one with it');
  const outBefore = (await api(p, '/insights/home?month=' + month)).out.cents;
  await p.goto(BASE + '/household?tab=places');
  await p.getByRole('button', { name: /SQ \*COFFEE HOUSE/ }).waitFor();
  await shot(p, 'places-list');
  await p.getByRole('button', { name: /SQ \*COFFEE HOUSE/ }).click();
  let pd = p.getByRole('dialog');
  await pd.getByLabel('Name', { exact: true }).fill("Joe's Coffee");
  await pd.getByRole('button', { name: 'Food' }).click();
  await pd.getByRole('button', { name: 'Coffee' }).click();
  await shot(p, 'places-sheet', { full: false });
  await pd.getByRole('button', { name: 'Save' }).click();
  await p.getByRole('button', { name: /RESTAURANT BISTRO/ }).click();
  pd = p.getByRole('dialog');
  await pd.getByLabel('Name', { exact: true }).fill("joe's coffee");
  await pd.getByRole('button', { name: 'Save' }).click();
  await p.getByRole('button', { name: /Joe's Coffee/ }).waitFor({ state: 'detached' }); // gone from "To name"
  await p.getByRole('radio', { name: 'Named' }).or(p.getByRole('button', { name: 'Named' })).first().click();
  await p.getByText('2 descriptors').waitFor();
  await shot(p, 'places-named');
  const named = (await api(p, '/places?filter=named')).places;
  ok(named.length === 1 && named[0].txnCount === 3 && named[0].aliasCount === 1, 'two descriptors became one place with 3 charges');
  ok((await api(p, '/insights/home?month=' + month)).out.cents === outBefore, 'grouping changed no total');
  await p.goto(BASE + '/transactions?month=' + month);
  await p.getByText("Joe's Coffee").first().click();
  ok(await p.getByRole('dialog').getByLabel('Place name').isVisible(), 'the edit sheet has a place name field');
  await shot(p, 'edit-sheet-place-name', { full: false });
  await p.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await p.setViewportSize(SIZES[390]);
  await p.goto(BASE + '/household?tab=places');
  await p.getByRole('button', { name: 'Named' }).click();
  await p.getByText('2 descriptors').waitFor();
  await shot(p, 'places-named');
  await p.goto(BASE + '/transactions?month=' + month);
  await p.getByText("Joe's Coffee").first().click();
  await shot(p, 'edit-sheet-place-name', { full: false });
  await p.setViewportSize(SIZES[1280]);

  console.log('shared spending: one charge counts for both people');
  let people = (await api(p, '/persons')).persons;
  if (people.length < 2) {
    const mk = await post('/persons', { displayName: 'Partner' });
    ok(mk.status < 300, `a second person was added (${mk.status})`);
    people = (await api(p, '/persons')).persons;
  }
  const homeAll = await api(p, '/insights/home?month=' + month);
  await p.goto(BASE + '/transactions?month=' + month);
  await p.getByText("Joe's Coffee").first().click();
  let sd = p.getByRole('dialog');
  await sd.getByRole('button', { name: /Both|Everyone/ }).click();
  await sd.getByText(/split equally/).waitFor();
  await shot(p, 'shared-edit-sheet', { full: false });
  await sd.getByRole('button', { name: 'Save' }).click();
  await p.getByRole('dialog').waitFor({ state: 'detached' });
  const sharedTxns = (await api(p, `/transactions?month=${month}`)).transactions.filter((t) => t.shared);
  ok(sharedTxns.length >= 1 && sharedTxns.every((t) => !t.personId), `the charge is shared (${sharedTxns.length} shared)`);
  const hAll = await api(p, '/insights/home?month=' + month);
  const h0 = await api(p, `/insights/home?month=${month}&personId=${people[0].id}`);
  const h1 = await api(p, `/insights/home?month=${month}&personId=${people[1].id}`);
  ok(hAll.out.cents === homeAll.out.cents, `marking it shared does not change the household total (${hAll.out.cents})`);
  ok(h0.out.cents + h1.out.cents === hAll.out.cents, `each person's share adds up to the household total exactly (${h0.out.cents} + ${h1.out.cents})`);
  await p.goto(BASE + `/transactions?month=${month}&who=${people[1].id}`);
  await p.getByText(/their share of/).first().waitFor();
  await shot(p, 'shared-person-view');
  await p.setViewportSize(SIZES[390]);
  await p.goto(BASE + `/transactions?month=${month}&who=${people[1].id}`);
  await p.getByText(/their share of/).first().waitFor();
  await shot(p, 'shared-person-view');
  await p.setViewportSize(SIZES[1280]);

  console.log('categories: add one from the picker, then see what is in it');
  await p.goto(BASE + '/review');
  await p.getByRole('button', { name: /transactions? need/ }).or(p.getByText(/need a look/)).first().waitFor();
  await p.locator('main li button, main [role=button]').first().click();
  const rv = p.getByRole('dialog');
  await rv.getByRole('button', { name: /^Food/ }).first().click();
  await rv.getByRole('button', { name: '+ New sub-category' }).click();
  await rv.getByLabel('New sub-category').fill('Bakery');
  await shot(p, 'review-new-subcategory', { full: false });
  await rv.getByRole('button', { name: 'Cancel adding' }).click();
  await p.goto(BASE + '/transactions?month=' + month);
  await p.getByText("Joe's Coffee").first().click();
  const cs = p.getByRole('dialog');
  await cs.getByRole('button', { name: '+ New category' }).click();
  await cs.getByLabel('New category').fill('Gadgets');
  await shot(p, 'picker-new-category', { full: false });
  await cs.getByLabel('New category').press('Enter');
  await cs.getByRole('button', { name: 'Gadgets', exact: false }).first().waitFor();
  ok(!!(await api(p, '/categories')).categories.find((c) => c.name === 'Gadgets'), 'the category made in the picker exists');
  await cs.getByRole('button', { name: 'Cancel' }).click();
  ok((await api(p, '/categories')).categories.some((c) => c.key === 'personal_care.beauty_cosmetics'), 'Beauty & cosmetics is seeded');
  await p.goto(BASE + '/household?tab=categories');
  await p.getByRole('link', { name: 'See transactions in Personal care' }).waitFor();
  await shot(p, 'categories-view-links');
  await p.getByRole('link', { name: 'See transactions in Food' }).click();
  await p.getByRole('status').first().waitFor();
  await shot(p, 'category-transactions', { full: false });
  ok(/category=/.test(p.url()) && /month=all/.test(p.url()), 'View opens the transactions of that category over all months');

  console.log('someone outside both groups is refused');
  const stranger = await browser.newContext();
  const sp = await stranger.newPage();
  await sp.goto(BASE + '/login');
  await sp.getByRole('link', { name: /sign in/i }).or(sp.getByRole('button', { name: /sign in/i })).first().click();
  await sp.locator('#as-stranger').click();
  await sp.waitForURL(/login/);
  ok(/not in a LedgerLens group/.test(await sp.innerText('body')), 'a user in neither group is told so');
  ok((await sp.request.get(BASE + '/api/me')).status() === 401, 'and has no session');

  await browser.close();
  // The signed-out visitor's first /api/me is a 401 by design; anything else is a bug.
  const unexpected = [...new Set(problems)].filter((x) => !/\/favicon\.ico$/.test(x) && x !== '401 /api/me' && !/status of 401/.test(x));
  ok(unexpected.length === 0, 'no console errors, page errors, failed API calls or nulls' + (unexpected.length ? ':\n    ' + unexpected.join('\n    ') : ''));
  console.log(failed ? `${failed} check(s) failed` : 'M1 gate passed');
  process.exit(failed ? 1 : 0);
};
main().catch((e) => { console.error(e); process.exit(1); });
