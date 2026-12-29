// The page: signed out or in, and which conversation is open. The address is
// #/ for the list, #/c/ID for a conversation, #/c/ID/changes for what it
// changed, #/c/ID/about for its name, model and cost,
// #/c/ID/back for going back to an earlier message and #/new for a new one.

import { About } from './about.js';
import * as api from './api.js';
import { Back } from './back.js';
import { Changes } from './changes.js';
import { button, el } from './dom.js';
import { List } from './list.js';
import { New } from './new.js';
import { Store } from './store.js';
import { Talk, draftFor } from './talk.js';

const $ = (id) => document.getElementById(id);
const main = $('main'), net = $('net');
let store = null, list = null, talk = null;

// The code leaves the address bar before anything else happens.
let code = codeIn(location.hash) || api.began();
if (location.hash.includes('code=')) history.replaceState(null, '', location.pathname + '#/');

function codeIn(text) {
  const m = /(?:^#|#)code=([A-Za-z0-9_-]{8,200})/.exec(text);
  return m ? m[1] : '';
}

// say speaks to a screen reader; alert interrupts it.
export function say(text, now = false) {
  const node = $(now ? 'alert' : 'say');
  node.textContent = '';
  setTimeout(() => { node.textContent = text; }, 50);
}

// lost collects the streams that are down. A short loss is not worth a word.
const down = new Set();
let bar = 0;
function lost(name) {
  return (state) => {
    state === 'lost' ? down.add(name) : down.delete(name);
    if (!down.size) {
      clearTimeout(bar);
      bar = 0;
      net.textContent = '';
    } else if (!bar) { // tries that fail one after the other do not put it off
      bar = setTimeout(tellLost, 1200);
    }
  };
}
function tellLost() {
  const text = (navigator.onLine === false ? 'You are offline. ' : 'No connection to your computer. ') + 'It goes on by itself.';
  if (net.textContent !== text) net.textContent = text;
  bar = setTimeout(tellLost, 5000);
}

function leave() {
  talk?.close();
  list?.close();
  store?.stop();
  talk = list = store = null;
  down.clear();
  clearTimeout(bar);
  bar = 0;
  net.textContent = '';
  document.title = 'OnlyBash';
}

function note(...children) {
  document.body.dataset.view = 'start';
  main.replaceChildren(el('div', { class: 'note' }, ...children));
}

function signedOut(why = '') {
  leave();
  if (location.hash.length > 2) history.replaceState(null, '', location.pathname + '#/');
  const wrong = el('p', { class: 'wrong', role: 'alert' }, why);
  const field = el('input', { class: 'field', id: 'code', name: 'code', type: 'text', autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false' });
  const enter = (e) => {
    e.preventDefault();
    const typed = field.value.trim();
    const given = codeIn(typed) || typed;
    if (!/^[A-Za-z0-9_-]{8,200}$/.test(given)) {
      wrong.textContent = 'This is no address or code of onlybash web.';
      field.focus();
      return;
    }
    signIn(given);
  };
  note(el('h1', {}, 'You are signed out'),
    el('p', {}, 'On your computer, run ', el('code', {}, 'onlybash web link'), ' and open the address that it prints. It works once, for 5 minutes.'),
    el('form', { on: { submit: enter } }, el('label', { for: 'code' }, 'Or paste the address here'), field, wrong,
      el('button', { type: 'submit', class: 'button main-one' }, 'Sign in')));
  if (why) field.focus();
}

// waiting says what is waited for, and after a while that it takes long.
let long = 0;
function waiting(text) {
  const line = el('p', { class: 'wait' }, text);
  note(el('div', { role: 'status' }, line));
  clearTimeout(long);
  long = setTimeout(() => { if (line.isConnected) line.after(el('p', {}, 'Your computer has not answered yet.')); }, 4000);
}

async function signIn(given) {
  waiting('Signing in…');
  try {
    await api.signIn(given);
    start();
  } catch (err) {
    if (err.status === 401 && api.hasKey()) {
      start(); // the address was used in this browser, which is signed in
    } else if (err.offline) {
      note(el('h1', {}, 'No connection'), el('p', {}, err.message), button('Try again', () => signIn(given), 'main-one'));
    } else {
      signedOut(err.message);
    }
  }
}

async function signOut() {
  try {
    await api.signOut();
  } catch (err) {
    if (err.status === 401) return; // it was already, and the page says so
    leave();
    note(el('h1', {}, 'Not signed out'), el('p', {}, err.message),
      el('p', {}, 'This browser stays signed in until it works. On your computer, ', el('code', {}, 'onlybash web devices'), ' lists it and can sign it out.'),
      button('Try again', signOut, 'main-one'), button('Back', start));
    return;
  }
  signedOut();
}

async function start() {
  if (!api.hasKey()) return signedOut();
  waiting('Connecting…');
  let me;
  try {
    me = await api.me();
  } catch (err) {
    if (err.status !== 401) note(el('h1', {}, err.offline ? 'No connection' : 'This did not work'), el('p', {}, err.message),
      err.offline && el('p', {}, 'Is ', el('code', {}, 'onlybash web'), ' still running there?'), button('Try again', start, 'main-one'));
    return;
  }
  store = new Store((err) => say(err.message, true));
  list = new List($('list'), store, signOut, me.new_conversations);
  let waited = '';
  store.addEventListener('counted', (e) => {
    title();
    if (e.detail !== waited && (waited = e.detail)) say(waited);
  });
  let known = null; // the questions that were there
  store.addEventListener('asks', () => {
    const now = new Set(store.asks.keys());
    if (known && [...now].some((id) => !known.has(id))) buzz();
    known = now;
  });
  store.start(lost('notices'));
  route();
}

// buzz is felt while the page is looked at; an iPhone cannot do it. A browser
// refuses it, and says so, before the page was touched.
function buzz() {
  if (document.visibilityState !== 'hidden' && navigator.userActivation?.hasBeenActive) navigator.vibrate?.(80);
}

function title() {
  const n = Number(document.documentElement.dataset.waits) || 0;
  document.title = (n ? `(${n}) ` : '') + (talk ? talk.title + ' · ' : '') + 'OnlyBash';
}

function route() {
  const given = codeIn(location.hash);
  if (given) { // a new address opened in this tab
    leave();
    history.replaceState(null, '', location.pathname + '#/');
    signIn(given);
    return;
  }
  if (!store) return;
  const m = /^#\/c\/([^/]+)(?:\/(changes|about|back))?$/.exec(location.hash), fresh = location.hash === '#/new';
  const id = fresh ? 'new' : m ? decodeURIComponent(m[1]) : '', View = fresh ? New : { changes: Changes, about: About, back: Back }[m?.[2]] || Talk;
  if (talk && talk.id === id && talk instanceof View) return;
  const back = talk;
  talk?.close();
  talk = null;
  lost('talk')('open');
  list.show(id);
  document.body.dataset.view = id ? 'talk' : 'list';
  if (id) {
    talk = new View(main, store, id, { lost: lost('talk'), say, title, draft: draftFor });
    talk.focus();
  } else {
    main.replaceChildren(el('p', { class: 'wait note' }, 'Choose a conversation.'));
    if (back) { list.show(back.id); list.focus(); list.show(''); }
  }
  title();
}

// The page ends above the keyboard of a phone where the browser does not do
// that by itself.
if (window.visualViewport) {
  const fit = () => document.body.style.setProperty('--seen', Math.round(visualViewport.height * visualViewport.scale) + 'px');
  visualViewport.addEventListener('resize', fit);
}

addEventListener('hashchange', route);
api.onSignedIn(() => { if (!store) start(); });
api.onSignedOut(() => signedOut(store ? 'You were signed out. Your computer ends a sign-in that was revoked or is too old.' : ''));
code ? signIn(code) : start();
code = '';
