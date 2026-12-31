// The list of conversations: those that wait for the person first.

import { button, el, inPage } from './dom.js';
import { stateWords } from './entries.js';
import { Find } from './find.js';
import { age, count, folder, oneLine } from './text.js';
import { when } from './store.js';
import { words } from './words.js';

export const titleOf = (row) => oneLine(row?.session?.title || row?.task?.input, 160) || words.untitled;

export class List {
  constructor(node, store, signOut, mayBegin) {
    this.node = node;
    this.store = store;
    this.links = new Map();
    this.current = '';
    this.head = el('header', {}, el('h1', {}, 'OnlyBash'), mayBegin && inPage('/new', { class: 'side', 'aria-label': words.newTitle }, words.new), button('Sign out', signOut, 'plain'));
    this.body = el('div', { on: { keydown: (e) => this.key(e) } });
    this.draw = this.draw.bind(this);
    this.find = new Find({ changed: this.draw, down: () => this.body.querySelector('a.row')?.focus() });
    node.replaceChildren(this.head, this.find.node, this.body);
    store.addEventListener('list', this.draw);
    store.addEventListener('asks', this.draw);
    this.clock = setInterval(this.draw, 30000);
    this.draw();
  }
  close() {
    clearInterval(this.clock);
    this.find.close();
    this.store.removeEventListener('list', this.draw);
    this.store.removeEventListener('asks', this.draw);
    this.node.replaceChildren();
  }

  show(id) { this.current = id; this.draw(); }
  focus() {
    const own = this.links.get(this.current)?.node;
    (own?.isConnected ? own : this.body.querySelector('a[aria-current]') || this.body.querySelector('a, button') || this.find.field).focus();
  }

  // The arrows go from row to row, and from the first up to the search.
  key(e) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step || e.altKey || e.ctrlKey || e.metaKey) return;
    const all = [...this.body.querySelectorAll('a.row')], at = all.indexOf(document.activeElement);
    if (at < 0) return;
    e.preventDefault();
    if (!at && step < 0) this.find.field.focus();
    else all[Math.min(all.length - 1, Math.max(0, at + step))].focus();
  }

  draw() {
    const s = this.store, had = document.activeElement;
    if (!s.loaded) {
      this.body.replaceChildren(s.error
        ? el('div', { class: 'note' }, el('h2', {}, 'The conversations could not be read'), el('p', {}, s.error.message), button('Try again', () => s.load()))
        : el('p', { class: 'wait' }, 'Reading your conversations…'));
      return;
    }
    const { waiting, busy, pinned, rest, archived } = s.groups(), parts = [];
    if (s.error && !s.error.offline) parts.push(el('div', { class: 'note' }, el('p', { class: 'wrong' }, s.error.message), button('Try again', () => s.load())));
    const group = (name, rows, kind = '') => {
      if (rows.length) parts.push(el('h2', { class: kind }, name), el('ul', { class: kind === 'waits' ? 'waiting' : '' }, rows.map((r) => el('li', {}, this.row(r, kind === 'waits')))));
    };
    group(`Waiting for you (${waiting.length})`, waiting, 'waits');
    group('Working', busy);
    group(words.pinned, pinned);
    group(waiting.length + busy.length + pinned.length ? 'Earlier' : 'Conversations', rest);
    if (!waiting.length && !busy.length && !pinned.length && !rest.length && !archived.length) {
      parts.push(el('div', { class: 'note' }, el('h2', {}, 'No conversations yet'),
        el('p', {}, 'Start one on your computer: run ', el('code', {}, 'onlybash'), ' in a project. It appears here by itself.')));
    }
    if (archived.length) {
      this.old ||= button('', () => { this.showsOld = !this.showsOld; this.draw(); }, 'plain');
      this.old.setAttribute('aria-expanded', String(!!this.showsOld));
      this.old.textContent = this.showsOld ? words.hideArchived : words.showArchived(archived.length);
      parts.push(this.old);
      if (this.showsOld) group(words.archivedOnes, archived);
    }
    if (s.next) parts.push(this.more ||= button('Show older conversations', async () => { await s.load(true); }));
    this.body.replaceChildren(...(this.find.on ? this.find.nodes(this.current) : parts));
    if (had && had !== document.activeElement && this.body.contains(had)) had.focus({ preventScroll: true });
    const n = waiting.length;
    document.documentElement.dataset.waits = n;
    s.tell('counted', n ? count(n, 'conversation waits', 'conversations wait') + ' for you' : '');
  }

  // row keeps its element, so that the focus stays on it.
  row(r, waits) {
    let link = this.links.get(r.id);
    if (!link) {
      link = { title: el('span', { class: 'title any', dir: 'auto' }), state: el('span'), place: el('span', { class: 'place' }), time: el('time') };
      link.node = inPage('/c/' + encodeURIComponent(r.id), { class: 'row' }, link.title, el('span', { class: 'under' }, link.state, link.place, link.time));
      this.links.set(r.id, link);
    }
    const [state, kind] = stateWords(r.task.state, waits), at = when(r);
    const set = (node, text) => { if (node.textContent !== text) node.textContent = text; };
    set(link.title, titleOf(r));
    set(link.state, state);
    link.state.className = kind;
    set(link.place, oneLine(folder(r.task.metadata?.project_dir), 80));
    set(link.time, age(at));
    link.time.dateTime = at;
    link.time.title = new Date(at).toLocaleString('en');
    r.id === this.current ? link.node.setAttribute('aria-current', 'page') : link.node.removeAttribute('aria-current');
    return link.node;
  }
}
