// The server's addresses, and nothing else of the page knows them. The
// contract is in docs/web.md.

const keyName = 'onlybash-web-key';
let key = '';
try { key = localStorage.getItem(keyName) || ''; } catch { /* a browser that keeps nothing */ }

let signedOut = () => {};
export const onSignedOut = (act) => { signedOut = act; };
let signedIn = () => {};
export const onSignedIn = (act) => { signedIn = act; };
export const hasKey = () => key !== '';

function keep(value) {
  key = value;
  try { value ? localStorage.setItem(keyName, value) : localStorage.removeItem(keyName); } catch { /* until the page is closed */ }
}
// Signing in or out in another tab counts here too.
addEventListener('storage', (e) => {
  if (e.key !== keyName) return;
  key = e.newValue || '';
  key ? signedIn() : signedOut();
});

// Problem is a request that did not work. message is a sentence to show.
export class Problem extends Error {
  constructor(status, code, message, wait = 0) {
    super(message);
    this.status = status;
    this.code = code;
    this.wait = wait; // seconds
  }
  get offline() { return this.code === 'offline'; }
}

async function request(method, path, { body, bytes, headers = {}, signal } = {}) {
  const used = key;
  let res;
  try {
    res = await fetch(path, {
      method, signal, credentials: 'same-origin', cache: 'no-store', redirect: 'error',
      headers: { 'X-OnlyBash-Web': used || '1', ...(body === undefined ? {} : { 'Content-Type': 'application/json' }), ...headers },
      body: bytes || (body === undefined ? undefined : JSON.stringify(body)),
    });
  } catch {
    throw new Problem(0, 'offline', 'OnlyBash on your computer cannot be reached.');
  }
  if (res.ok) return res;
  let error = {};
  try { error = (await res.json()).error || {}; } catch { /* a proxy's page */ }
  if (res.status === 401 && path !== '/web/sign-in' && used === key) {
    keep('');
    signedOut();
  }
  throw new Problem(res.status, error.code || '', error.message || `The server answered with an error (${res.status}).`, Number(res.headers.get('Retry-After')) || 0);
}

const pause = (ms) => new Promise((done) => setTimeout(done, ms));

async function read(path, query = {}) {
  const words = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== undefined));
  for (let left = 3; ; left--) {
    try {
      const res = await request('GET', path + (words.size ? '?' + words : ''), { signal: AbortSignal.timeout(30000) });
      return await res.json();
    } catch (err) {
      if (!(err instanceof Problem)) throw new Problem(0, 'offline', 'The connection ended before the answer was complete.');
      if ((err.status !== 429 && err.status !== 503) || left <= 0) throw err;
      await pause(1000 * Math.min(10, err.wait || 1));
    }
  }
}

async function write(path, body = {}, signal, wait = 30000) {
  const limit = AbortSignal.timeout(wait);
  const res = await request('POST', path, { body, signal: signal ? AbortSignal.any?.([limit, signal]) || signal : limit });
  return res.status === 204 ? null : res.json().catch(() => null);
}

const id = encodeURIComponent;

// A sign-in that began is kept with its tab until it is answered: when the
// page is loaded again in its middle, or the answer is lost, the same tab can
// ask for it once more. Nobody else can: attempt is a secret of the tab.
const beganName = 'onlybash-web-signing-in';
export function began() {
  try { return JSON.parse(sessionStorage.getItem(beganName))?.code || ''; } catch { return ''; }
}
function attemptOf(code) {
  try {
    const was = JSON.parse(sessionStorage.getItem(beganName));
    if (was?.code === code) return was.attempt;
  } catch { /* none */ }
  const attempt = newId() + newId();
  try { sessionStorage.setItem(beganName, JSON.stringify({ code, attempt })); } catch { /* then a lost answer is lost */ }
  return attempt;
}
export async function signIn(code) {
  try {
    const answer = await write('/web/sign-in', { code, attempt: attemptOf(code) });
    if (!answer?.key) throw new Problem(0, 'offline', 'The connection ended before the answer was complete.');
    keep(answer.key);
    sessionStorage.removeItem(beganName);
  } catch (err) {
    if (err.status === 401) try { sessionStorage.removeItem(beganName); } catch { /* nothing is there */ }
    throw err;
  }
}
export async function signOut() {
  await write('/web/sign-out'); // until it is done, the key still opens everything
  keep('');
}
export const me = () => read('/web/me');

export const sessions = (query) => read('/v1/sessions', query);
export const session = (s) => read(`/v1/sessions/${id(s)}`);
export const transcript = (s, query) => read(`/v1/sessions/${id(s)}/transcript`, query);
export const folders = () => read('/web/folders');
export const begin = (like, text, attempt, mentions, model, effort) => write('/web/conversations', { like, text, id: attempt, ...(model ? { model } : {}), ...(effort ? { effort } : {}), ...(mentions?.length ? { mentions } : {}) });
export const commands = (s, fresh) => read(`/web/sessions/${id(s)}/commands`, { new: fresh ? 1 : undefined });
// Both ask the model: a summary takes up to ten minutes, a side question three.
export const compact = (s, instructions) => write(`/web/sessions/${id(s)}/compact`, { instructions }, undefined, 630000);
export const aside = (s, what, signal) => write(`/web/sessions/${id(s)}/aside`, what, signal, 200000);
export const arrange = (s, how) => write(`/web/sessions/${id(s)}/list`, how);
export const files = (s, query, fresh) => write(`/web/sessions/${id(s)}/files`, { query: query.slice(0, 300), ...(fresh ? { new: true } : {}) });
// search changes nothing; the words are in the body, as addresses are kept in
// logs. One at a time is answered, and another device may be the one.
export async function search(query, signal) {
  for (let left = 3; ; left--) {
    try {
      const got = await write('/web/search', { query }, signal);
      if (!got?.found) throw new Problem(0, 'offline', 'The connection ended before the answer was complete.');
      return got;
    } catch (err) {
      if (err.code !== 'busy' || left <= 0 || signal.aborted) throw err;
      await pause(1000);
    }
  }
}
export const about = (s, fresh) => read(`/web/sessions/${id(s)}/about`, { new: fresh ? 1 : undefined });
export const rename = (s, title) => write(`/web/sessions/${id(s)}/title`, { title });
export const setModel = (s, model, confirmed) => write(`/web/sessions/${id(s)}/model`, { model, ...(confirmed ? { confirmed } : {}) });
export const plan = (s) => read(`/web/sessions/${id(s)}/plan`);
export const rewindable = (s) => read(`/web/sessions/${id(s)}/rewind`);
export const rewind = (s, body) => write(`/web/sessions/${id(s)}/rewind`, body);
export const changed = (s, path) => read(`/web/sessions/${id(s)}/changes`, { path });
export const tasks = (query) => read('/v1/tasks', query);
export const task = (t) => read(`/v1/tasks/${id(t)}`);
export const approvals = () => read('/v1/approvals', { state: 'pending' });

// again: it was sent before, and the answer did not come.
export const send = (s, text, message, again, pictures, effort, mentions) => write(`/web/sessions/${id(s)}/send`, { text, id: message, ...(again ? { again } : {}), ...(effort ? { effort } : {}), ...(mentions?.length ? { mentions } : {}), ...(pictures?.length ? { pictures } : {}) });
export async function addPicture(blob) {
  const res = await request('POST', '/web/pictures', { bytes: blob, headers: { 'Content-Type': 'application/octet-stream' }, signal: AbortSignal.timeout(90000) });
  return res.json();
}
export const stop = (t) => write(`/v1/tasks/${id(t)}/cancel`);
export const answer = (a, body) => write(`/v1/approvals/${id(a)}/answer`, body);
export const decline = (a) => write(`/v1/approvals/${id(a)}/decision`, { decision: 'denied' });
export const hold = (a) => write(`/v1/approvals/${id(a)}/hold`);

// newId names a message, so that sending it twice sends it once.
export function newId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, '0')).join('');
}

// Frames takes the bytes of an event stream as text, in pieces, and calls out
// with each event's id and data.
export class Frames {
  constructor(out) { this.out = out; this.rest = ''; this.id = ''; this.data = []; }
  push(text) {
    const lines = (this.rest + text).split('\n');
    this.rest = lines.pop();
    for (let line of lines) {
      if (line.endsWith('\r')) line = line.slice(0, -1);
      if (line === '') {
        if (this.data.length) this.out(this.data.join('\n'), this.id);
        this.data = [];
      } else if (line.startsWith('data:')) {
        this.data.push(line.slice(line[5] === ' ' ? 6 : 5));
      } else if (line.startsWith('id:')) {
        this.id = line.slice(3).trim();
      }
    }
  }
}

const quiet = 45000; // the server says something every 15 seconds

// follow reads a stream until `event` returns true, and comes back by itself:
// after a loss, and when the page is looked at again. A page that nobody sees
// holds no connection: a browser has only six for one address.
// state('open'|'lost') says how it is. The function it returns ends it.
export function follow(path, { after = '', event, state = () => {}, failed = () => {} }) {
  let over = false, last = after, current = null, wake = () => {};
  const seen = () => document.visibilityState !== 'hidden';
  const look = () => { if (seen()) wake(); else current?.abort(); };
  const online = () => wake();
  document.addEventListener('visibilitychange', look);
  addEventListener('online', online);
  const end = () => {
    if (over) return;
    over = true;
    document.removeEventListener('visibilitychange', look);
    removeEventListener('online', online);
    current?.abort();
    wake();
    state('open');
  };
  const rest = (ms) => new Promise((done) => { wake = done; if (ms !== Infinity) setTimeout(done, ms); });

  (async () => {
    let tries = 0;
    while (!over) {
      if (!seen()) { await rest(Infinity); continue; }
      current = new AbortController();
      const mine = current;
      let watch;
      const heard = () => { clearTimeout(watch); watch = setTimeout(() => mine.abort(), quiet); };
      try {
        heard();
        const res = await request('GET', path, { signal: mine.signal, headers: last ? { 'Last-Event-ID': last } : {} });
        state('open');
        const frames = new Frames((data, seq) => {
          if (over) return;
          if (seq) last = seq;
          let value;
          try { value = JSON.parse(data); } catch { return; }
          if (event(value) === true) end();
        });
        const reader = res.body.getReader(), decoder = new TextDecoder();
        for (;;) {
          const { done, value } = await reader.read();
          if (done || over) break;
          tries = 0;
          heard();
          frames.push(decoder.decode(value, { stream: true }));
        }
      } catch (err) {
        if (!over && err instanceof Problem && [400, 401, 403, 404].includes(err.status)) {
          end();
          failed(err);
        }
      }
      clearTimeout(watch);
      if (over) break;
      if (!seen()) continue;
      state('lost');
      await rest(Math.min(15000, 500 * 2 ** tries++) * (0.75 + Math.random() / 2));
    }
  })();
  return end;
}

export const changes = (options) => follow('/v1/events/stream', options);
export const events = (t, options) => follow(`/v1/tasks/${id(t)}/events/stream`, options);
