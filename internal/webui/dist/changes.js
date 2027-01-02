// What a conversation changed: the files, and the lines of each that is
// opened. Only to read.

import * as api from './api.js';
import { button, el, inPage } from './dom.js';
import { titleOf } from './list.js';
import { oneLine, printable } from './text.js';
import { words } from './words.js';

export class Changes {
  constructor(main, store, id, { say, title }) {
    Object.assign(this, { store, id, say, tellTitle: title });
    this.name = el('h1', { class: 'any', dir: 'auto', tabindex: -1 });
    this.body = el('div', { class: 'talk changes' });
    main.replaceChildren(
      el('header', { class: 'top' }, inPage('/c/' + encodeURIComponent(id), { class: 'back', 'aria-label': words.back }, '←'), el('div', { class: 'names' }, this.name)),
      el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': words.changes }, this.body));
    this.draw = this.draw.bind(this);
    store.addEventListener('list', this.draw);
    this.draw();
    this.load();
  }

  close() {
    this.gone = true;
    this.store.removeEventListener('list', this.draw);
  }
  focus() { this.name.focus({ preventScroll: true }); }

  draw() {
    this.title = words.changesTitle(titleOf(this.store.rows.get(this.id)));
    if (this.name.textContent !== this.title) this.name.textContent = this.title;
    this.tellTitle?.();
  }

  async load(again = false) {
    if (!again) this.body.replaceChildren(el('p', { class: 'wait' }, words.reading));
    let got;
    try {
      got = await api.changed(this.id);
    } catch (err) {
      if (this.gone) return;
      this.body.replaceChildren(el('div', { class: 'note', role: 'alert' }, el('h2', {}, words.notRead), el('p', {}, err.message), button(words.tryAgain, () => this.load())));
      return;
    }
    if (this.gone) return;
    const files = got.files || [], sum = (what) => files.reduce((n, f) => n + (f[what] || 0), 0);
    const said = got.reason ? words.notKnown(oneLine(got.reason)) : files.length ? words.sum(files.length, sum('added'), sum('removed')) : words.none;
    const read = button(words.readAgain, () => this.load(true));
    this.body.replaceChildren(...[
      el('p', {}, said),
      files.length > 0 && el('p', {}, words.about),
      files.length > 0 && el('ul', {}, files.map((f) => el('li', {}, this.file(f)))),
      got.behind && el('p', {}, words.behind),
      got.more && el('p', {}, words.more),
      files.length > 0 && el('p', {}, words.secretNote),
      read,
    ].filter(Boolean));
    if (again) read.focus({ preventScroll: true });
    this.say(said);
  }

  file(f) {
    const name = el('span', { class: 'file any', dir: 'auto' }, printable(f.path));
    const about = [f.state, f.was && words.was(printable(f.was)), f.bytes !== undefined && words.bytes(f.bytes), f.secret && words.secret].filter(Boolean).join(' · ');
    const under = about && el('span', { class: 'about' }, about);
    if (f.secret || (!f.added && !f.removed)) return el('div', { class: 'closed' }, name, under);
    const counts = el('span', { class: 'count' }, el('span', { 'aria-hidden': 'true' }, el('span', { class: 'in' }, '+' + f.added), ' ', el('span', { class: 'out' }, '−' + f.removed)),
      el('span', { class: 'unseen' }, words.counted(f.added, f.removed)));
    const inside = el('div');
    const node = el('details', { on: { toggle: () => { if (node.open && !node.read) { node.read = true; this.lines(f, inside, node); } } } }, el('summary', {}, name, counts, under), inside);
    return node;
  }

  async lines(f, inside, node) {
    inside.replaceChildren(el('p', { class: 'about', role: 'status' }, words.reading));
    try {
      const got = await api.changed(this.id, f.path);
      if (this.gone) return;
      const kind = { '+': 'in', '-': 'out', '@': 'at' };
      inside.replaceChildren(...[
        got.lines?.length ? el('pre', { class: 'diff', tabindex: 0, role: 'group', 'aria-label': words.diffOf(oneLine(f.path)) }, got.lines.map((l) => el('span', { class: kind[l[0]] }, l || ' ')))
          : el('p', { class: 'about' }, got.secret ? words.secret : words.noText),
        got.cut && el('p', { class: 'about' }, words.cut),
      ].filter(Boolean));
    } catch (err) {
      if (this.gone) return;
      node.read = false;
      inside.replaceChildren(el('p', { class: 'wrong', role: 'alert' }, err.message), button(words.tryAgain, () => { node.read = true; this.lines(f, inside, node); }));
    }
  }
}
