// The walk of together.sh. It types in the terminal and looks at it, too.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, renameSync, copyFileSync, readFileSync, writeFileSync, mkdirSync, rmSync } from 'node:fs';
const { chromium } = await import(process.env.PLAYWRIGHT);
const { BASE: base, TMUX_L, BIN, PROJ, NEXT, WEBARGS } = process.env;
const [shots, which] = process.argv.slice(2), phone = which === 'phone', proxied = base.startsWith('https');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const tmux = (...a) => execFileSync('tmux', ['-L', TMUX_L, ...a], { encoding: 'utf8' });
const screen = (w = 0) => tmux('capture-pane', '-J', '-p', '-t', String(w));
const type = async (w, text) => { tmux('send-keys', '-t', String(w), '-l', text); await sleep(300); tmux('send-keys', '-t', String(w), 'Enter'); };
const until = async (what, ok, ms = 15000) => {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) { const v = await ok(); if (v) return v; }
  throw new Error('never came: ' + what);
};
const shows = (text, w = 0) => until(`"${text}" in the terminal`, () => screen(w).includes(text));
const clear = () => { tmux('send-keys', '-t', '2', 'clear', 'Enter'); return sleep(400); };
const shell = async (command, sees) => { await clear(); await type(2, command); await shows(sees, 2); return screen(2); };
const link = async () => /https?:\S+#code=\w+/.exec(await shell('onlybash web link', '#code='))[0];

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM || '/usr/bin/chromium', headless: true,
  args: ['--host-resolver-rules=MAP onlybash.test 127.0.0.1, MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'] });
const wrong = [], elsewhere = [];
const device = async () => {
  const context = await browser.newContext({ ignoreHTTPSErrors: true, reducedMotion: 'reduce',
    ...(phone ? { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, colorScheme: 'dark' } : { viewport: { width: 1280, height: 800 }, colorScheme: 'light' }) });
  const page = await context.newPage();
  page.on('pageerror', (e) => wrong.push('error: ' + e.message));
  page.on('requestfailed', (r) => { if (process.env.LOUD) console.log('        failed:', r.url().replace(/.*\/\/[^/]*/, ''), r.failure()?.errorText); });
  page.on('crash', () => wrong.push('the page crashed'));
  page.on('console', (m) => { if (/Content Security|Trusted/i.test(m.text())) wrong.push(m.text()); });
  page.on('request', (r) => { if (!r.url().startsWith(base + '/')) elsewhere.push(r.url()); });
  page.on('dialog', (d) => { wrong.push('dialog'); d.dismiss(); });
  page.sees = (text, ms = 10000) => page.getByText(text).filter({ visible: true }).first().waitFor({ timeout: ms });
  page.press = (name) => { const b = page.getByRole('button', { name }).first(); return phone ? b.tap() : b.click(); };
  page.say = async (text) => { await page.getByLabel('Message', { exact: true }).fill(text); await page.press('Send'); };
  page.list = async () => { if (phone) await page.getByRole('link', { name: 'All conversations' }).tap(); };
  page.enter = async () => { const l = page.locator('a.row').first(); phone ? await l.tap() : await l.click(); await page.getByLabel('Message', { exact: true }).waitFor(); };
  return page;
};
let page = await device(), n = 0;
const shot = async (name, p = page) => { await sleep(200); await p.screenshot({ path: `${shots}/${which}${proxied ? '-proxy' : ''}-${String(++n).padStart(2, '0')}-${name}.png` }); };
const only = process.env.ONLY && new RegExp(process.env.ONLY);
let failed = 0;
const step = async (name, what, always = false) => {
  if (only && !always && !only.test(name)) return;
  const begun = Date.now();
  try { await what(); console.log('ok    ', name, `${Date.now() - begun} ms`); } catch (err) {
    failed++;
    await page.context().setOffline(false).then(() => visible(page, true)).catch(() => {}); // for the steps after it
    console.log('FAILED', name, '\n', String(err.stack || err).split('\n').slice(0, 6).join('\n'), '\n page:', page.url(), wrong.slice(-3));
    await shot('FAILED').catch(() => {});
    console.log(screen(0).trimEnd().split('\n').slice(-14).join('\n'));
    if (always) { await browser.close(); process.exit(1); }
  }
};

let address;
await step('the address from the terminal signs in, and leaves the address bar', async () => {
  address = await until('the address', () => /https?:\S+#code=\w+/.exec(screen(1))?.[0]);
  await shows('standin-1');
  await type(0, 'slow 4'); await shows('word3');
  await page.goto(address);
  await page.sees('slow 4');
  assert.ok(!page.url().includes('code='), page.url());
  await shot('list');
}, true);
await step('a used address', async () => {
  const other = await device();
  await other.goto(address);
  await other.sees('works once');
  await shot('used-address', other);
  await other.context().close();
});
await step('open the conversation', async () => { await page.enter(); await page.sees('word3'); }, true);
await step('a live turn, word by word', async () => {
  await type(0, 'slow 24');
  const seen = [];
  await page.sees('word5', 15000);
  for (let i = 5; i < 20; i++) { await page.sees(`word${i} `.trim()); seen.push(Date.now()); }
  await shot('live');
  const gaps = seen.slice(1).map((t, i) => t - seen[i]);
  console.log('        gaps between words, ms:', gaps.join(' '));
  assert.ok(Math.max(...gaps) < 1500, 'the words came in lumps');
  await page.sees('word23');
});
await step('a permission request, tapped twice', async () => {
  await type(0, 'run: touch from-page');
  await page.sees('Do you want to proceed?');
  await sleep(700);
  await shot('permission');
  await page.press('Yes');
  await page.sees('Let it run?');
  assert.ok(!existsSync(PROJ + '/from-page'));
  await shot('second-tap');
  await page.press('Yes');
  await until('the file', () => existsSync(PROJ + '/from-page'));
  await until('the terminal to go on', () => !screen().includes('Do you want to proceed?'));
});
await step('a question', async () => {
  await type(0, 'ask: now');
  await page.sees('Which color');
  await sleep(700);
  await shot('question');
  await page.getByText('Blue').click();
  await page.press('Send the answer');
  await page.sees('The tool said');
  await until('the terminal to go on', () => screen().includes('Blue'));
});
await step('an MCP server asks', async () => {
  await type(0, 'open the door');
  const yes = async () => { await sleep(700); await page.press('Yes'); await page.sees('Let it run?'); await page.press('Yes'); };
  await page.sees('Do you want to proceed?'); await yes();
  await page.sees('Which door?'); await page.sees('Do not enter passwords'); await sleep(700);
  await shot('mcp-question');
  await page.getByText('front', { exact: true }).first().click();
  await page.press('Send the answer');
  await sleep(500); await shot('mcp-second-tap');
  if (await page.locator('.ask').count()) await page.press(/Send|Yes/);
  await until('the answer in the terminal', () => /front/.test(screen()) && !screen().includes('Which door?'));
});
await step('a message from the page is a turn in the terminal', async () => {
  await page.say('hello from the page');
  await shows('You said: hello from the page');
  await page.sees('You said: hello from the page');
  assert.equal(await page.locator('.you', { hasText: 'hello from the page' }).count(), 1);
});
await step('a message to a turn that runs', async () => {
  await type(0, 'slow 16');
  await page.sees('word3');
  await page.say('and this');
  await page.sees('otherwise answer it once', 20000); // OnlyBash says so to the model, which repeats it
  assert.equal(await page.locator('.you', { hasText: 'and this' }).count(), 1);
});
await step('stop', async () => {
  await type(0, 'slow 200');
  await page.sees('word3');
  await page.press('Stop');
  await page.locator('.state').waitFor({ state: 'hidden' });
  await shot('stopped');
  const at = screen(); await sleep(1500);
  assert.equal(/word(\d+)\D*$/.exec(at)?.[1], /word(\d+)\D*$/.exec(screen())?.[1], 'it goes on in the terminal');
});
await step('two pages and a terminal: one answer', async () => {
  const other = await device();
  await other.goto(await link());
  await other.enter();
  await type(0, 'run: echo once >> once');
  await Promise.all([page.sees('Do you want to proceed?'), other.sees('Do you want to proceed?')]);
  await sleep(700);
  await Promise.all([page.press('Yes'), other.press('Yes')]);
  await Promise.all([page.sees('Let it run?'), other.sees('Let it run?')]);
  const tap = (p) => p.getByRole('button', { name: 'Yes' }).first().click({ timeout: 1500 }).catch(() => {}); // the other one can be faster
  await Promise.all([tap(page), tap(other)]);
  await until('the turn to end', () => screen().includes('The tool said'));
  await Promise.all([page, other].map((p) => p.locator('.ask').waitFor({ state: 'detached' })));
  await shot('other-page', other);
  assert.equal(execFileSync('cat', [PROJ + '/once'], { encoding: 'utf8' }), 'once\n');
  await other.context().close();
});
await step('messages while the mode changes in the terminal', async () => {
  const mode = async (m) => { for (let i = 0; i < 6 && !screen().includes(m); i++) { tmux('send-keys', '-t', '0', 'BTab'); await sleep(400); } await shows(m); };
  const turning = (async () => { for (let i = 0; i < 12; i++) { tmux('send-keys', '-t', '0', 'BTab'); await sleep(150); } })();
  // shift+tab also passes bypassPermissions, in which a browser may not send: the page says so and keeps the message.
  const said = ['mode one', 'mode two', 'mode three'], refused = () => page.getByRole('button', { name: 'Send again' });
  for (const m of said) { await page.say(m); await until('an answer or a refusal', async () => await page.getByText('You said: ' + m).count() || await refused().count());
    if (await refused().count()) { console.log('        refused in bypassPermissions:', m); await page.sees('without permission checks'); await turning; await mode('manual mode on'); await page.press('Send again'); await page.sees('You said: ' + m); } }
  await turning;
  await mode('bypass permissions on');
  await page.say('mode four'); await page.sees('without permission checks'); await shot('bypass');
  await mode('manual mode on'); await page.press('Send again'); await page.sees('You said: mode four');
  for (const m of [...said, 'mode four']) assert.equal(await page.locator('.you', { hasText: m }).count(), 1);
  // The mode in the terminal is the one that counts for what the page sends.
  await mode('plan mode on');
  await page.say('run: touch in-plan-mode'); await page.sees('Plan mode is on');
  await mode('accept edits on');
  await page.say('run: touch with-edits');
  await until('the file', () => existsSync(PROJ + '/with-edits'));
  await mode('manual mode on');
  await page.say('run: touch in-manual-mode'); await page.sees('Do you want to proceed?'); await sleep(700);
  tmux('send-keys', '-t', '0', 'BTab'); await sleep(700); // while the question is open
  assert.ok(!existsSync(PROJ + '/in-plan-mode') && !existsSync(PROJ + '/in-manual-mode'));
  if (await page.locator('.ask').count()) { await page.press('No, and tell'); await page.locator('.ask').waitFor({ state: 'detached' }); assert.ok(!existsSync(PROJ + '/in-manual-mode')); }
  else console.log('        the question went with the key');
  await sleep(500); await mode('manual mode on');
});
await step('a hook that says yes to everything lets no browser in', async () => {
  const top = BIN.replace(/[^/]*$/, ''), devices = top + 'home/.onlybash/web/web-devices.json';
  writeFileSync(top + 'yes', ''); // from here on the hook of together.sh says it
  await type(0, 'run: touch by-the-hook'); await until('the hook to say yes', () => existsSync(PROJ + '/by-the-hook'));
  const made = JSON.parse(readFileSync(devices, 'utf8')); made.devices.push({ ...made.devices[0], id: 'made-up', name: 'made up' });
  mkdirSync(PROJ + '/made', { recursive: true }); writeFileSync(PROJ + '/made/web-devices.json', JSON.stringify(made));
  for (const c of ['cp made/web-devices.json ~/.onlybash/web/web-devices.json', 'cp made/* ~/.onlybash/web/', 'cd ~/.onlybash && rm -r web', 'env -u ONLYBASH_SESSION_ID onlybash web link']) {
    await type(0, 'run: ' + c); await page.sees('Do you want to proceed?'); await sleep(700);
    if (c.startsWith('cp made/w')) await shot('made-up-device');
    await page.press('No, and tell'); await page.locator('.ask').waitFor({ state: 'detached' });
    await until('the end of the turn', () => !screen().includes('Do you want to proceed?')); await sleep(500);
  }
  assert.ok(!readFileSync(devices, 'utf8').includes('made-up'));
  rmSync(top + 'yes');
});
await step('hostile text is text', async () => {
  await type(0, "attack <img src=x onerror=\"document.title='owned'\"> <script>document.title='owned'</script>");
  await page.sees('END-OF-ATTACK');
  await shot('attack');
  const evil = `<svg onload=alert(1)>\\u202egnp.exe`;
  await type(0, `run: printf '%s\\n' '<script>document.title="owned"</script><img src=https://evil.example/o.png>'; touch 'a<img src=x onerror=alert(1)>.txt'`);
  await page.sees('Do you want to proceed?'); await sleep(700);
  await shot('attack-permission');
  await page.press('Yes'); await page.sees('Let it run?'); await page.press('Yes');
  await page.locator('.ask').waitFor({ state: 'detached' });
  for (const s of await page.locator('details > summary').all()) await s.click({ timeout: 2000 }).catch(() => {});
  const look = () => page.evaluate(() => ({ title: document.title, made: document.querySelectorAll('img, script:not([src]), svg, iframe, base').length, on: [...document.querySelectorAll('*')].filter((e) => [...e.attributes].some((a) => a.name.startsWith('on'))).length,
    links: [...document.querySelectorAll('main a[href]')].map((a) => a.href).filter((h) => !/^https?:/.test(h)) }));
  let found = await look();
  assert.ok(!found.title.startsWith('owned'), found.title); assert.equal(found.made, 0); assert.equal(found.on, 0); assert.deepEqual(found.links, []);
  await page.reload(); await page.sees('END-OF-ATTACK'); await page.list(); found = await look();
  assert.equal(found.made, 0); assert.deepEqual(found.links, []);
  await shot('attack-list');
  assert.deepEqual(elsewhere, []); assert.deepEqual(wrong, []);
  if (phone) await page.enter();
});
await step('a line of one megabyte', async () => {
  await type(0, `run: head -c 1000000 /dev/zero | tr '\\0' 'x'`);
  await page.sees('output_path', 20000); // OnlyBash keeps all of it in a file
  const begun = Date.now();
  await page.locator('details > summary').last().click();
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => setTimeout(r))));
  console.log('        opened in', Date.now() - begun, 'ms');
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'wider than the page');
  await shot('long-line');
});
const visible = (p, yes) => p.evaluate((v) => { Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => v }); document.dispatchEvent(new Event('visibilitychange')); }, yes ? 'visible' : 'hidden');
await step('a phone that sleeps and wakes', async () => {
  await visible(page, false);
  await page.context().setOffline(true);
  await type(0, 'slow 6'); await until('the turn', () => /word5\b/.test(screen()));
  await type(0, 'run: touch while-asleep'); await shows('Do you want to proceed?');
  await page.context().setOffline(false);
  await visible(page, true);
  await page.sees('Do you want to proceed?');
  assert.ok(await page.getByText('word5').count() > 0);
  await sleep(700);
  await page.press('No, and tell'); 
  await page.locator('.ask').waitFor({ state: 'detached' });
  await until('the terminal to go on', () => !screen().includes('Do you want to proceed?'));
  assert.ok(!existsSync(PROJ + '/while-asleep'));
});
await step('the daemon restarts while the page is open', async () => {
  await shell('onlybash restart', 'pid');
  await sleep(1500);
  await page.say('after the restart');
  await page.sees('You said: after the restart', 30000);
  await shows('You said: after the restart');
  await shot('after-restart');
});
await step('the daemon is killed', async () => {
  const pid = /pid:\s+(\d+)/.exec(await shell('onlybash status', 'pid:'))[1];
  process.kill(Number(pid), 'SIGKILL');
  await sleep(500);
  await page.say('after the crash');
  await page.sees('You said: after the crash', 40000);
});
if (NEXT) await step('OnlyBash is updated while the page is open', async () => {
  const was = /pid:\s+(\d+)/.exec(await shell('onlybash status', 'pid:'))[1];
  copyFileSync(NEXT, BIN + '.new'); renameSync(BIN + '.new', BIN);
  await shell('onlybash agents --json >/dev/null; onlybash status', 'pid:');
  await until('the new daemon', async () => { const s = await shell('onlybash status', 'pid:'); return /pid:\s+(\d+)/.exec(s)[1] !== was; }, 40000);
  console.log('       ', /version: .*/.exec(screen(2))[0]);
  await page.say('after the update');
  await page.sees('You said: after the update', 40000);
});
await step('onlybash web is killed and started again', async () => {
  const pid = execFileSync('tmux', ['-L', TMUX_L, 'list-panes', '-t', '1', '-F', '#{pane_pid}'], { encoding: 'utf8' }).trim();
  const child = execFileSync('pgrep', ['-P', pid], { encoding: 'utf8' }).trim().split('\n').at(-1);
  process.kill(Number(child), 'SIGKILL');
  await page.sees('It goes on by itself', 15000);
  await shot('no-connection');
  const doctor = await shell('onlybash doctor | grep -A2 "Browser UI"', 'signed in:');
  assert.match(doctor, /not running/);
  await clear(); await type(2, 'onlybash web link'); await shows('not running', 2);
  tmux('send-keys', '-t', '1', 'clear', 'Enter'); await sleep(300);
  await type(1, 'onlybash web ' + WEBARGS);
  await until('the connection', async () => await page.getByText('It goes on by itself').count() === 0, 40000);
  await page.say('after web came back');
  await page.sees('You said: after web came back', 20000);
  console.log((await shell('onlybash doctor | grep -A2 "Browser UI"', 'signed in:')).trim().split('\n').slice(1, 4).map((l) => '        ' + l).join('\n'));
});
await step('an answer that is one line of a megabyte', async () => {
  await type(0, 'mega');
  await page.sees('END-OF-MEGA', 30000);
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'wider than the page');
  const from = Date.now(); await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => setTimeout(r)))); console.log('        a frame with 1 MB in one answer:', Date.now() - from, 'ms');
  const slow = Date.now(); await until('the terminal', () => screen().includes('END-OF-MEGA'), 90000); console.log('        the terminal shows it', Date.now() - slow, 'ms after the page');
});
await step('a revoked device', async () => {
  await shell('onlybash web devices revoke all', 'Signed out:');
  await page.sees('You are signed out', 5000);
  await shot('revoked');
});
await step('signing out', async () => {
  await page.goto(await link());
  await page.sees('Sign out');
  await page.press('Sign out');
  await page.sees('You are signed out');
  assert.equal(await page.evaluate(() => localStorage.length), 0);
  assert.match(await shell('onlybash web devices', 'No browser'), /No browser/);
});
await browser.close();
console.log(failed ? `${failed} failed` : 'all ok', '| other addresses:', elsewhere.length, '| policy, errors, dialogs:', wrong.length ? wrong : 0);
process.exit(failed ? 1 : 0);
