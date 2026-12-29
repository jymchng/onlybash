// The search over all conversations, also those that the list has not read:
// in their names and in what was said. Its field stands above the list, and
// what it finds takes the list's place while there are words in it.

import * as api from './api.js';
import { button, el, inPage } from './dom.js';
import { age, count, oneLine } from './text.js';
import { words } from './words.js';

const least = 2, rest = 300; // characters; milliseconds after the last key

export class Find {
  constructor({ changed, down }) {
    this.changed = changed;
    this.for = ''; // what is looked for
    this.got = null; // the answer, and `asked`, what it is an answer to
    this.error = null;
    this.field = el('input', {
      type: 'search', class: 'field', 'aria-label': words.search, placeholder: words.search, autocomplete: 'off', autocapitalize: 'none', enterkeyhint: 'search',
      on: {
        input: () => this.typed(),
        keydown: (e) => {
          if (e.isComposing) return;
          if (e.key === 'Escape' && this.field.value) { e.preventDefault(); this.clear(); }
          if (e.key === 'ArrowDown') { e.preventDefault(); down(); }
          if (e.key === 'Enter' && !e.repeat) { e.preventDefault(); this.ask(); }
        },
      },
    });
    this.told = el('p', { class: 'told', role: 'status', hidden: true });
    this.node = el('search', { role: 'search' }, this.field, this.told);
  }

  get on() { return this.for.length >= least; }

  close() {
    clearTimeout(this.timer);
    this.asking?.abort();
  }

  clear() {
    this.field.value = '';
    this.typed();
    this.field.focus();
  }

  typed() {
    const now = this.field.value.trim().replace(/\s+/g, ' ');
    if (now === this.for) return;
    this.for = now;
    this.close();
    this.asking = null;
    this.error = null;
    if (this.on) this.timer = setTimeout(() => this.ask(), rest);
    else this.got = null;
    this.tell();
  }

  async ask() {
    this.close();
    if (!this.on) return;
    const mine = this.asking = new AbortController(), asked = this.for;
    this.error = null;
    this.tell();
    try {
      const got = await api.search(asked, mine.signal);
      if (this.asking !== mine) return;
      this.got = { ...got, asked };
    } catch (err) {
      if (this.asking !== mine) return;
      this.error = err;
    }
    this.asking = null;
    this.tell();
  }

  // tell says in one line how it stands, and has the list drawn.
  tell() {
    const g = this.got, now = g && g.asked === this.for;
    let text = '';
    if (this.on && !this.error) {
      if (!now) text = words.searching;
      else if (!g.found.length) text = words.foundNone(oneLine(g.asked, 60));
      else text = words.found(g.found.length);
      if (now && g.more) text += ' ' + (g.found.length >= 50 ? words.foundMore : words.foundPart(g.searched));
      if (now && g.unread) text += ' ' + words.foundUnread(g.unread);
    }
    this.told.hidden = !text;
    if (this.told.textContent !== text) this.told.textContent = text;
    this.changed();
  }

  // nodes are what stands in the list's place. They are made once for each
  // answer, so that the focus stays where it is.
  nodes(current) {
    const about = this.error || this.got;
    if (this.made !== about) {
      this.made = about;
      this.shown = this.build();
      this.rows = this.shown.flatMap((n) => [...n.querySelectorAll('a.row')]);
    }
    this.got?.found.forEach((f, i) => {
      const row = this.rows[i];
      if (row) f.session_id === current ? row.setAttribute('aria-current', 'page') : row.removeAttribute('aria-current');
    });
    return this.shown;
  }

  build() {
    if (this.error) {
      return [el('div', { class: 'note', role: 'alert' }, el('h2', {}, words.notSearched), el('p', {}, this.error.message), button(words.tryAgain, () => { this.field.focus(); this.ask(); }))];
    }
    if (!this.got) return [];
    return [this.got.found.length > 0 && el('ul', { 'aria-label': words.foundTitle }, this.got.found.map((f) => el('li', {}, this.row(f)))),
      button(words.searchEnd, () => this.clear(), 'plain')].filter(Boolean);
  }

  row(f) {
    const at = new Date(f.at), title = oneLine(f.title || f.input, 160) || words.untitled;
    return inPage('/c/' + encodeURIComponent(f.session_id), { class: 'row' },
      el('span', { class: 'title any', dir: 'auto' }, marked(title, this.got.asked)),
      f.text && el('span', { class: 'said' }, (f.role === 'user' ? words.youSaid : words.itSaid) + ' ', el('span', { class: 'any', dir: 'auto' }, marked(oneLine(f.text), this.got.asked))),
      el('span', { class: 'under' }, f.archived && el('span', {}, words.archived), el('span', { class: 'place' }, oneLine(f.folder, 80)), el('time', { datetime: f.at, title: at.toLocaleString('en') }, age(f.at))));
  }
}

// marked is a line with the words marked where they stand first.
export function marked(line, asked) {
  const at = line.toLowerCase().length === line.length ? line.toLowerCase().indexOf(asked.toLowerCase()) : -1;
  if (at < 0) return [line];
  return [line.slice(0, at), el('mark', {}, line.slice(at, at + asked.length)), line.slice(at + asked.length)];
}
