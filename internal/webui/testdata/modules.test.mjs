import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { all, shape } from './dom.mjs';
import { el } from '../dist/dom.js';
import { markdown, settled } from '../dist/markdown.js';
import { age, plainOutput, printable, took } from '../dist/text.js';
import { fromEntries, toolAbout, toolEnded, toolResult } from '../dist/entries.js';

globalThis.addEventListener = () => {};
const { Frames } = await import('../dist/api.js');

const drawn = (text) => shape(markdown(text));

test('markdown', () => {
  for (const [text, want] of [
    ['one\ntwo\n\nthree', 'p("one\\ntwo") p("three")'],
    ['# Big #\n###### small', 'h3("Big") h6("small")'],
    ['**bold** *it* _it_ ~~no~~ `a*b`', 'p(strong("bold") " " em("it") " " em("it") " " del("no") " " code("a*b"))'],
    ['snake_case_name 2*3*4 **', 'p("snake_case_name 2" em("3") "4 **")'],
    ['**a *b* c**', 'p(strong("a " em("b") " c"))'],
    ['```go\nif a < b {\n\t**x**\n```\nafter', 'pre(code("if a < b {\\n    **x**")) p("after")'],
    ['```\nnever closed', 'pre(code("never closed"))'],
    ['- a\n- b\n  - c\n- d', 'ul(li("a") li("b" ul(li("c"))) li("d"))'],
    ['3. a\n4. b', 'ol(li("a") li("b"))'],
    ['1. a\n\n   more\n\n2. b', 'ol(li("a" p("more")) li("b"))'],
    ['- [x] done\n- [ ] open', 'ul(li("☑ " "done") li("☐ " "open"))'],
    ['> quoted\n> more\n\nout', 'blockquote(p("quoted\\nmore")) p("out")'],
    ['| a | b |\n|---|:-:|\n| 1 | `2` |', 'div(table(thead(tr(th("a") th("b"))) tbody(tr(td("1") td(code("2"))))))'],
    ['a\n---\nb', 'p("a") hr() p("b")'],
    ['\\*no\\*', 'p("*no*")'],
  ]) assert.equal(drawn(text), want, text);
});

test('hostile text is text', () => {
  for (const text of ['<script>alert(1)</script>', '<img src=x onerror=alert(1)>', '# <b>x</b>', '`<i>`', '- <svg onload=x>', '| <a> | b |\n|---|---|\n| <b> | c |', '```<x>\n</code><script>\n```']) {
    const names = new Set(['p', 'h3', 'code', 'ul', 'li', 'div', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'pre']);
    const walk = (n) => n.childNodes.forEach((c) => { if (c.nodeName !== '#text') assert.ok(names.has(c.nodeName.toLowerCase()), c.nodeName + ' of ' + text); walk(c); });
    walk(markdown(text));
  }
});

test('links lead to the web and say where', () => {
  for (const text of ['[x](javascript:alert(1))', '[x](data:text/html,1)', '[x](//evil.example)', '[x](file:///etc/passwd)', '[x](JaVaScRiPt:1)', '[x](/web/sign-out)', '[x](https://good.example@evil.example)'])
    assert.equal(all(markdown(text), 'a').length, 0, text);
  const [a] = all(markdown('[https://good.example](https://evil.example/x)'), 'a');
  assert.deepEqual(a.attributes, { href: 'https://evil.example/x', target: '_blank', rel: 'noopener noreferrer' });
  assert.match(markdown('[https://good.example](https://evil.example/x)').textContent, /\(evil\.example\)$/);
  // The words around the real host do not hide it.
  for (const label of ['https://bank.example/?from=evil.example', 'bank.example/evil.example', 'evil.example.bank.example', 'https://evil.example@bank.example', 'evil.example is bank.example', 'https://bank.example#evil.example', 'bank.example\\evil.example', 'https://evil.example:444/x'])
    assert.match(markdown('[' + label + '](https://evil.example/x)').textContent, / \(evil\.example\)$/, label);
  for (const label of ['https://evil.example/x', 'evil.example', 'http://evil.example/other', 'EVIL.example/x'])
    assert.equal(markdown('[' + label + '](https://evil.example/x)').textContent, label);
  assert.equal(all(markdown('See https://a.example/b_(c).'), 'a')[0].attributes.href, 'https://a.example/b_(c)');
  // A picture is a link too: loading it would tell somebody that it was seen.
  assert.equal(all(markdown('![p](https://a.example/p.png)'), 'img').length, 0);
  assert.equal(all(markdown('![p](https://a.example/p.png)'), 'a').length, 1);
});

test('no text makes it hang', () => {
  for (const piece of ['[', '![', '*a ', '**', '_', '`', '``a`', '[a](', '](', '> ', '- ', '\\', '|', '|-', '~~a', '[a[b]', 'http://', '\n', '  \n', '# ', '((', '[x](http://a.b/((', '- a\n ', '* * ']) {
    const text = piece.repeat(40000 / piece.length), from = performance.now();
    markdown(text);
    settled(text);
    assert.ok(performance.now() - from < 3000, JSON.stringify(piece) + ' takes ' + (performance.now() - from));
  }
});

test('a text that grows ends as when it comes at once', () => {
  const text = 'One **two**\nthree\n\n- a\n\n- b\n\n  c\n\nText\n\n```sh\na\n\nb\n```\n\n1. x\n2. y\n\nEnd';
  for (let size = 1; size < 9; size++) {
    let all = '', done = 0, out = '';
    for (let i = 0; i < text.length; i += size) {
      all += text.slice(i, i + size);
      const n = settled(all.slice(done));
      if (n) out += ' ' + drawn(all.slice(done, done + n));
      done += n;
    }
    assert.equal((out + ' ' + drawn(all.slice(done))).replace(/ +/g, ' ').trim(), drawn(text), 'in pieces of ' + size);
  }
});

test('characters that hide are written out', () => {
  assert.equal(printable('rm \u202egpj.exe'), 'rm \\u202egpj.exe');
  assert.equal(printable('a\u200bb\u2066\x07\x1b'), 'a\\u200bb\\u2066\\u0007\\u001b');
  assert.equal(printable('ls\u{e0041}'), 'ls\\u{e0041}');
  assert.equal(printable('a\u200cb'), 'a\\u200cb');
  for (const kept of ['tab\tline\n', 'שלום', 'می\u200cخواهم', '👩\u200d💻', '❤\ufe0f', 'e\u0301', '日本'])
    assert.equal(printable(kept), kept);
  assert.equal(plainOutput('\x1b[31mred\x1b[0m\x1b]0;x\x07'), 'red\\u001b]0;x\\u0007');
});

test('elements take no code', () => {
  for (const name of ['onclick', 'href', 'src', 'style', 'srcdoc', 'action', 'formaction']) assert.throws(() => el('a', { [name]: 'x' }), name);
});

test('entries', () => {
  const at = '2026-12-28T10:00:00Z';
  const items = fromEntries([
    { role: 'user', content: 'Fix it', files: ['Read a.go'], task_id: 'tsk_1', timestamp: at },
    { role: 'user', notices: [{ text: 'Agent done', state: 'completed', detail: 'x' }] },
    { role: 'assistant', content: 'Looking.', tool_calls: [{ id: 'c1', name: 'bash', arguments: '{"command":"ls -l"}' }, { id: 'c2', name: 'todo_write', arguments: '{}' }] },
    { role: 'tool', name: 'bash', tool_call_id: 'c1', content: '{"stdout":"a\\nb\\n","exit_code":0}' },
    { role: 'tool', name: 'todo_write', tool_call_id: 'c2', content: '{}' },
    { role: 'assistant', content: 'Done.', notice: 'Another model answered', stopped: true },
  ]);
  assert.deepEqual(items.map((i) => i.kind), ['you', 'news', 'answer', 'call', 'result', 'news', 'answer', 'news']);
  assert.equal(items[4].output, 'a\nb');
  assert.deepEqual(toolResult('{"stdout":"x\\n","stderr":"no\\n","exit_code":2}'), { summary: 'Error: Exit code 2', output: 'x\nno', failed: true });
  assert.equal(toolResult('{"error":"refused"}').summary, 'Error: refused');
  assert.equal(toolResult('plain words').output, 'plain words');
  assert.equal(toolAbout('bash', '{"command":"a \\u202e b"}').about, 'a \\u202e b');
  assert.equal(toolAbout('bash', 'not json', 'ls').about, 'ls');
  assert.equal(toolEnded({ summary: 'one', output: ['two'], more: 3 }).output, 'one\ntwo\n… 3 more lines');
});

test('an event stream in any pieces', () => {
  const text = 'retry: 1000\n\nid: 1\ndata: {"a":1}\n\n: ping\n\nid: 2\r\ndata: x\r\ndata: y\r\n\r\ndata: z\n\nid: 9\ndata: cut';
  for (let size = 1; size < 12; size++) {
    const got = [], f = new Frames((data, id) => got.push([id, data]));
    for (let i = 0; i < text.length; i += size) f.push(text.slice(i, i + size));
    assert.deepEqual(got, [['1', '{"a":1}'], ['2', 'x\ny'], ['2', 'z']]);
  }
});

test('times', () => {
  const now = Date.parse('2026-12-28T10:00:00Z');
  assert.equal(age('2026-12-28T09:59:50Z', now), 'now');
  assert.equal(age('2026-12-28T09:50:00Z', now), '10 min');
  assert.equal(age('2026-12-27T07:00:00Z', now), '1 d');
  assert.equal(took(125000), '2m 5s');
});

test('a late answer hides no question', async () => {
  globalThis.document.visibilityState = 'visible';
  const { Store } = await import('../dist/store.js');
  const ask = (id) => ({ approval_id: id, task_id: 't', session_id: 's' });
  let asked = 0;
  const answers = [[], [ask('new')]];
  globalThis.fetch = async (path) => {
    const n = asked;
    if (path.startsWith('/v1/approvals')) {
      asked++;
      await new Promise((done) => setTimeout(done, n === 0 ? 60 : 5)); // the first answer is slow
      return Response.json({ approvals: answers[Math.min(n, 1)] });
    }
    return Response.json({ task_id: 't', session_id: 's' });
  };
  const store = new Store(() => {});
  await Promise.all([store.readAsks(), store.readAsks()]);
  assert.deepEqual([...store.asks.keys()], ['new']);
  assert.equal(store.asksOf('s').length, 1);
});

test('a turn whose commands run open says so', async () => {
  globalThis.CSS ||= { supports: () => false };
  const { Talk } = await import('../dist/talk.js');
  const said = [], to = { known: 5, news: (text, state) => said.push([text, state]) };
  for (const at of [1, 9]) Talk.prototype.event.call(to, { type: 'settings.switches_off', at: new Date(at).toISOString(), data: { message: 'Commands run without the sandbox' } });
  assert.deepEqual(said, [['Commands run without the sandbox', 'warn']]);
});

test('no word is said twice', () => {
  const all = [...readFileSync(new URL('../dist/words.js', import.meta.url), 'utf8').matchAll(/^  (\w+):/gm)].map((m) => m[1]);
  assert.ok(all.length > 50);
  assert.deepEqual(all.filter((w, i) => all.indexOf(w) !== i), []); // the last would win, in silence
});

test('the word after an @', async () => {
  const { atWord, typedWords, written } = await import('../dist/complete.js');
  assert.deepEqual(atWord('see @int'), { from: 4, query: 'int' });
  assert.deepEqual(atWord('@"my no'), { from: 0, query: 'my no' });
  assert.deepEqual(atWord('(@'), { from: 1, query: '' });
  assert.deepEqual(typedWords(`${written(`it's "so" .txt`)}#2 ${written('"x".txt')}.`), [`it's "so" .txt#2`, '"x".txt']);
  assert.deepEqual(atWord(`@'it'\\''s "s`), { from: 0, query: `it's "s` });
  for (const none of [`@'a "b"' `, 'a@b', '@a b', '@"a" ', 'x', '']) assert.equal(atWord(none), null, none);
  for (const [name, want] of [['a/b.go', '@a/b.go'], ['my notes.txt', '@"my notes.txt"'], ['odd.', '@"odd."'], ['a(1).txt', '@"a(1).txt"'], ['a "b" c', `@'a "b" c'`], [`it's "so"`, `@'it'\\''s "so"'`]]) assert.equal(written(name), want);
  assert.deepEqual(typedWords('a@b.c @x.go, (@y/z.go) @"my notes.txt"#1-2 and @w.md#3.'), ['x.go', 'y/z.go', 'my notes.txt#1-2', 'w.md#3']);
});
