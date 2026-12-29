// A walk through the page in a real browser, on a phone's width and on a
// desk's, against the stand-in of standin_test.go:
//
//   WEBUI_STANDIN=127.0.0.1:8099 go test -count=1 -timeout 0 -run TestStandIn ./internal/webui &
//   PLAYWRIGHT=/path/to/node_modules/playwright-core/index.mjs INSTABOX_HEADLESS=1 \
//     node internal/webui/testdata/walk.mjs http://127.0.0.1:8099 SHOTS [phone|desk]
//
// Start the stand-in anew for each run. It is not part of CI, which has no
// browser; the modules' own tests are (modules.test.mjs).

import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
const { chromium } = await import(process.env.PLAYWRIGHT || 'playwright-core');

const [base, shots, which = 'phone'] = process.argv.slice(2);
const phone = which === 'phone';
mkdirSync(shots, { recursive: true });
// No address but this computer's: the page needs none, and Chromium's own calls
// to its maker can crash its network process, which then forgets the cookies.
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM || '/usr/bin/chromium', headless: true,
  args: ['--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1'] });
const context = await browser.newContext(phone
  ? { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true, colorScheme: 'dark', reducedMotion: 'reduce' }
  : { viewport: { width: 1280, height: 800 }, colorScheme: 'light', reducedMotion: 'reduce' });
const page = await context.newPage();
const wrong = [], elsewhere = [];
page.on('pageerror', (e) => wrong.push('error: ' + e.message));
page.on('console', (m) => { if (/Content Security|Trusted/i.test(m.text())) wrong.push(m.text()); });
page.on('request', (r) => { if (!r.url().startsWith(base)) elsewhere.push(r.url()); });
page.on('dialog', (d) => { wrong.push('dialog'); d.dismiss(); });

const act = async (name, body = {}) => (await fetch(`${base}/standin/${name}`, { method: 'POST', body: JSON.stringify(body) })).json();
const event = (session, kind, data = {}) => act('event', { session, kind, data });
let n = 0;
const shot = async (name) => { await page.waitForTimeout(150); await page.screenshot({ path: `${shots}/${String(++n).padStart(2, '0')}-${name}.png` }); };
const sees = (text) => page.getByText(text).filter({ visible: true }).first().waitFor({ timeout: 8000 });
const press = (name) => { const b = page.getByRole('button', { name }).first(); return phone ? b.tap() : b.click(); };
const list = async () => { if (phone) await page.getByRole('link', { name: 'All conversations' }).tap(); };
const open = async (name) => { const l = page.getByRole('link', { name }).first(); phone ? await l.tap() : await l.click(); };
const step = async (name, what) => {
  try {
    await what();
  } catch (err) {
    await shot('FAILED').catch(() => {});
    console.log('FAILED', name, page.url(), wrong, err);
    process.exit(1);
  }
  console.log('ok', name);
};

// fits: nothing is wider than the page, and what is tapped is large enough.
const fits = async () => {
  const bad = await page.evaluate(() => {
    const out = [];
    if (document.documentElement.scrollWidth > innerWidth) out.push('wider than the page: ' + document.documentElement.scrollWidth);
    for (const b of document.querySelectorAll('button, a.row, a.back, summary, textarea, .pick')) {
      const r = b.getBoundingClientRect(), least = b.matches('summary') ? 28 : 44;
      if (r.width && (r.height < least - 0.5 || r.left < -1 || r.right > innerWidth + 1)) out.push(`${b.tagName} ${b.textContent.slice(0, 30)} ${r.width}x${r.height}`);
      if (r.width && !(b.textContent.trim() || b.getAttribute('aria-label') || b.labels?.length)) out.push('no name: ' + b.outerHTML);
    }
    return out;
  });
  assert.deepEqual(bad, []);
};

await step('signed out', async () => {
  await page.goto(base + '/');
  await sees('You are signed out');
  await shot('signed-out');
  await fits();
});
await step('a wrong code', async () => {
  await page.goto(base + '/#code=not-a-good-one');
  await sees('does not work any more');
  assert.ok(!page.url().includes('code='), page.url());
});
await step('signing in takes the code out of the address', async () => {
  await page.goto(base + '/#code=standin-code');
  await sees('Waiting for you (1)');
  assert.ok(!page.url().includes('code='), page.url());
});
await step('the list', async () => {
  await sees('Retry logic for the upload client');
  assert.match(await page.locator('.list ul').first().textContent(), /Which database/);
  await shot('list');
  await fits();
});
await step('hostile text is text', async () => {
  await open(/img src=x/);
  await sees('Sign in again');
  await page.locator('details.tool > summary').first().click();
  await sees('Result');
  const found = await page.evaluate(() => ({ title: document.title, made: document.querySelectorAll('main img, main script, main svg, main iframe').length, links: [...document.querySelectorAll('main .answer a')].map((a) => a.href) }));
  assert.ok(!/^owned/.test(found.title));
  assert.equal(found.made, 0);
  assert.deepEqual(found.links, ['https://evil.example/login', 'https://evil.example/seen.png']);
  assert.match(await page.locator('.tool').first().textContent(), /\\u202ecod\.exe/);
  await page.locator('.scroll').evaluate((e) => { e.scrollTop = 0; });
  await shot('hostile-text');
  await fits();
  await list();
});
await step('an answer with Markdown', async () => {
  await open(/Release notes/);
  await sees('The archive can be');
  await fits();
  await shot('conversation');
  await page.locator('details.tools > summary').click();
  await page.locator('details.tool.failed > summary').click();
  await sees('no entry for 0b2d9aa');
  await shot('calls-open');
  await list();
});
await step('a turn, live', async () => {
  await open(/Retry logic/);
  await sees('grep -rn');
  await sees('Tasks: 1 of 3 done');
  await event('ses_retry', 'tool.start', { tool_call_id: 'r2', tool: 'bash', command: 'go test ./internal/upload', arguments: '{"command":"go test ./internal/upload"}' });
  await event('ses_retry', 'tool.output', { tool_call_id: 'r2', tail: ['=== RUN   TestBrokenConnection', '    try 2 of 5 after 400ms'] });
  await sees('try 2 of 5');
  await shot('live');
  await fits();
  await event('ses_retry', 'tool.end', { tool_call_id: 'r2', tool: 'bash', summary: 'ok  internal/upload  1.204s' });
  await sees('2 calls');
  for (const text of ['The upload is sent up to **five', ' times** now', ', with a pause that doubles.\n\n- `400ms`', ' first\n- 6 s at most\n\n']) await event('ses_retry', 'model.delta', { turn: 2, text });
  await sees('five times');
});
await step('a message to a turn that runs', async () => {
  await page.getByLabel('Message').fill('Use jitter, too.');
  await press('Send');
  await sees('read after the present step');
  const { body } = (await act('log')).at(-1);
  assert.equal(body.text, 'Use jitter, too.');
  await event('ses_retry', 'user.message', { ids: [body.id], texts: [body.text] });
  await page.getByText('read after the present step').waitFor({ state: 'detached' });
  assert.equal(await page.getByText('Use jitter, too.').count(), 1);
});
await step('a permission, asked twice where the terminal does', async () => {
  const question = 'rm -r ~/projects/uploader/tmp\n\nThis removes a folder.\n\nDo you want to proceed?';
  const early = page.evaluate(() => new Promise((done) => {
    const o = new MutationObserver(() => { const b = document.querySelector('.ask .main-one'); if (b) { o.disconnect(); b.click(); done(); } });
    o.observe(document.body, { childList: true, subtree: true });
  }));
  await act('ask', { data: { approval_id: 'apr_rm', task_id: 'tsk_ses_retry', session_id: 'ses_retry', state: 'pending', kind: 'question', questions: [{ kind: 'permission', header: 'Bash command', question, in_terminal: true, options: [{ label: 'Yes', comment: true, confirm: 'This cannot be undone. Remove the folder?' }, { label: 'No, and tell OnlyBash what to do differently (esc)', comment: true }] }] } });
  await early; // a tap meant for what stood here before
  await sees('OnlyBash asks: Bash command');
  assert.equal(await page.getByText('cannot be undone').count(), 0);
  await page.waitForTimeout(700);
  await shot('permission');
  await fits();
  await press('Yes');
  await sees('This cannot be undone');
  assert.equal(await page.evaluate(() => document.activeElement.textContent), 'Back');
  await shot('asked-twice');
  await press('Yes');
  await page.locator('.ask').waitFor({ state: 'detached' });
  assert.deepEqual((await act('log')).at(-1).body, { answers: { [question]: 'Yes' }, confirmed: true });
});
await step('answered in another place', async () => {
  await act('ask', { data: { approval_id: 'apr_two', task_id: 'tsk_ses_retry', session_id: 'ses_retry', state: 'pending', kind: 'question', questions: [{ kind: 'permission', header: 'Edit file', question: 'Edit send.go\n\nDo you want to proceed?', options: [{ label: 'Yes', comment: true }, { label: 'No', comment: true }] }] } });
  await sees('Edit send.go');
  await act('answered', { id: 'apr_two' });
  await sees('Answered in another place');
  assert.equal(await page.locator('.ask').count(), 0);
});
await step('the connection is lost and comes back', async () => {
  await context.setOffline(true);
  await act('cut');
  await sees('It goes on by itself');
  await page.getByLabel('Message').fill('Sent while offline');
  await press('Send');
  await sees('Not sent');
  await shot('no-connection');
  await event('ses_retry', 'model.delta', { turn: 3, text: 'Written while you were away.' });
  await context.setOffline(false);
  await sees('Written while you were away.');
  await page.getByText('It goes on by itself').waitFor({ state: 'detached', timeout: 20000 }).catch(() => {});
  assert.equal(await page.locator('#net').textContent(), '');
  assert.equal(await page.getByText('Written while you were away.').count(), 1);
  assert.equal(await page.getByText('grep -rn').count(), 1, 'nothing is drawn twice');
  await press('Send again');
  await sees('read after the present step');
});
await step('a page that is not seen holds no stream', async () => {
  const see = (state) => page.evaluate((s) => { Object.defineProperty(document, 'visibilityState', { value: s, configurable: true }); document.dispatchEvent(new Event('visibilitychange')); }, state);
  await see('hidden');
  await event('ses_retry', 'model.delta', { turn: 3, text: ' And hidden.' });
  await page.waitForTimeout(500);
  assert.equal(await page.getByText('And hidden.').count(), 0);
  await see('visible');
  await sees('And hidden.');
});
await step('stop', async () => {
  await press('Stop');
  await sees('Stopped');
  await sees('The turn ended before it read this');
  assert.equal((await act('log')).at(-1).path, '/v1/tasks/tsk_ses_retry/cancel');
  // The task is read once more before the turn ends, and that answer is late.
  await page.route(/\/v1\/tasks\/tsk_\d+$/, async (route) => {
    try {
      const response = await route.fetch();
      await new Promise((done) => setTimeout(done, 1500));
      await route.fulfill({ response });
    } catch { /* the page did not want it any more */ }
  });
  await press('Send again'); // a turn of its own now
  await sees('Working');
  await event('ses_retry', 'model.delta', { turn: 1, text: 'Hello again.' });
  await event('ses_retry', 'task.completed', { output: 'Hello again.' });
  await page.locator('.state').waitFor({ state: 'hidden' });
  await page.waitForTimeout(2500);
  await page.unroute(/\/v1\/tasks\/tsk_\d+$/);
  assert.equal(await page.getByText('Hello again.').count(), 1);
  assert.equal(await page.getByText('Sent while offline').count(), 1);
  await list();
});
await step('questions of the agent', async () => {
  await open(/Which database fits/);
  await sees('OnlyBash has 2 questions');
  await page.waitForTimeout(700);
  await page.getByLabel('PostgreSQL').check();
  await page.getByLabel('Daily sums').check();
  await shot('questions');
  await press('Send the answers');
  await page.locator('.ask').waitFor({ state: 'detached' });
  assert.deepEqual((await act('log')).at(-1).body.answers, { 'Which database shall I use?': 'PostgreSQL', 'What has to be kept?': 'Raw events, Daily sums' });
  await list();
});
await step('5,000 entries stay smooth', async () => {
  await open(/Move the store/);
  await sees('Step 2500');
  await sees(/earlier entries/);
  await shot('long');
  await page.getByLabel('Message').fill('');
  const from = Date.now();
  while (await page.locator('.earlier').count()) {
    await page.locator('.scroll').evaluate((e) => { e.scrollTop = 0; });
    await page.waitForTimeout(20);
    assert.ok(Date.now() - from < 240000, 'reading all takes too long');
  }
  const all = await page.evaluate(() => document.querySelectorAll('.part > *').length);
  assert.equal(all, 1 + 2 * 2500);
  // What the page's thread works for a frame, while it scrolls and while one
  // writes: its own time, so that a busy computer does not count.
  const cdp = await context.newCDPSession(page);
  await cdp.send('Performance.enable', { timeDomain: 'threadTicks' });
  const worked = async () => (await cdp.send('Performance.getMetrics')).metrics.find((m) => m.name === 'TaskDuration').value * 1000;
  const perFrame = async (frames, act) => {
    const before = await worked();
    await page.evaluate(async ([count, how]) => {
      const s = document.querySelector('.scroll'), field = document.getElementById('line');
      for (let i = 0; i < count; i++) {
        if (how === 'scroll') s.scrollTop += 400;
        else { field.value += 'x'; field.dispatchEvent(new Event('input')); }
        await new Promise(requestAnimationFrame);
      }
    }, [frames, act]);
    return (await worked() - before) / frames;
  };
  const scroll = await perFrame(100, 'scroll'), write = await perFrame(50, 'write');
  console.log(`   ${all} rows, all read in ${Date.now() - from} ms; work for a frame: ${scroll.toFixed(1)} ms scrolling, ${write.toFixed(1)} ms writing`);
  assert.ok(scroll < 16 && write < 16);
  await list();
});
if (!phone) {
  await step('with the keyboard alone', async () => {
    await page.keyboard.press('Tab');
    await page.locator('a.row').first().focus();
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await page.waitForTimeout(300);
    assert.equal(await page.evaluate(() => document.activeElement.tagName), 'H1', 'the focus goes to the conversation');
    const order = [];
    for (let i = 0; i < 12; i++) {
      await page.keyboard.press('Tab');
      order.push(await page.evaluate(() => document.activeElement.getAttribute('aria-label') || document.activeElement.textContent.slice(0, 20)));
      if (order.at(-1) === 'Message') break;
    }
    assert.equal(order[0], 'What was said', order.join(' | '));
    assert.equal(order.at(-1), 'Message', order.join(' | '));
    await page.keyboard.type('With the keyboard');
    await shot('keyboard');
    await page.keyboard.press('Enter');
    await sees('Working');
    await page.keyboard.press('Shift+Tab');
    assert.equal(await page.evaluate(() => document.activeElement.textContent), 'Stop');
    await page.keyboard.press('Enter');
    await sees('Stopped');
  });
}
await step('an error of the server', async () => {
  await act('mode', { kind: 'broken' });
  await page.reload();
  await sees('The OnlyBash daemon does not answer');
  await shot('server-error');
  await act('mode', { kind: '' });
  await press('Try again');
  await sees('Release notes');
});
await step('no conversations', async () => {
  await act('empty');
  await page.goto(base + '/#/');
  await page.reload();
  await sees('No conversations yet');
  await shot('empty');
});
await step('revoked', async () => {
  await act('revoke');
  await sees('You were signed out');
  assert.equal(await page.evaluate(() => localStorage.length), 0);
});
assert.deepEqual(elsewhere, [], 'nothing leaves for another address');
assert.deepEqual(wrong, []);
await browser.close();
console.log('all well');
