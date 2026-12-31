// A new conversation, in a folder where the person had one in a terminal.

import * as api from './api.js';
import { Complete, commandIn } from './complete.js';
import { button, el, inPage } from './dom.js';
import { oneLine, printable } from './text.js';
import { words } from './words.js';

let draft = ''; // what was written and did not go
let first = ''; // the folder that is chosen at first
export const startIn = (dir) => { first = dir || ''; };

export class New {
  constructor(main, store, id, { say, title }) {
    Object.assign(this, { id, say, title: words.newTitle });
    this.name = el('h1', { tabindex: -1 }, words.newTitle);
    this.body = el('div', { class: 'talk new' });
    main.replaceChildren(
      el('header', { class: 'top' }, inPage('/', { class: 'back', 'aria-label': words.all }, '←'), el('div', { class: 'names' }, this.name)),
      el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': words.newTitle }, this.body));
    title();
    this.load();
  }

  close() { this.gone = true; draft = this.field?.value || draft; }
  focus() { this.name.focus({ preventScroll: true }); }

  async load() {
    this.body.replaceChildren(el('p', { class: 'wait' }, words.readingFolders));
    let got;
    try {
      got = await api.folders();
    } catch (err) {
      if (this.gone) return;
      this.body.replaceChildren(el('div', { class: 'note', role: 'alert' }, el('h2', {}, words.foldersNotRead), el('p', {}, err.message), button(words.tryAgain, () => this.load())));
      return;
    }
    if (this.gone) return;
    const list = got.folders || [];
    if (!list.length) {
      this.body.replaceChildren(el('p', {}, got.off ? words.newOff(oneLine(got.off, 400)) : words.noFolders));
      return;
    }
    const at = Math.max(0, list.findIndex((p) => p.folder === first));
    first = '';
    this.about = el('p', { class: 'about', 'aria-live': 'polite' });
    const pick = (p, i) => {
      const box = el('input', { type: 'radio', name: 'folder', value: p.like, checked: i === at, on: { change: () => this.chosen(p) } });
      return el('label', { class: 'pick' }, box, el('span', { class: 'any' }, printable(p.folder)));
    };
    this.field = el('textarea', { class: 'field', id: 'first', rows: 3, dir: 'auto', enterkeyhint: 'enter' });
    this.field.value = draft;
    this.complete = new Complete(this.field, () => ({ id: this.place.like, fresh: true }), { say: this.say });
    this.wrong = el('p', { class: 'wrong', role: 'alert' });
    this.go = el('button', { type: 'submit', class: 'button main-one' }, words.start);
    this.field.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.isComposing && (e.ctrlKey || e.metaKey)) { e.preventDefault(); this.begin(); }
    });
    this.body.replaceChildren(el('form', { on: { submit: (e) => { e.preventDefault(); this.begin(); } } },
      el('fieldset', {}, el('legend', {}, words.folder), list.map(pick)),
      this.about, el('label', { for: 'first' }, words.firstMessage), this.complete.node, this.field, this.wrong, this.go));
    this.chosen(list[at]);
  }

  chosen(p) {
    this.place = p;
    this.about.textContent = words.begins(p.mode) + (p.left?.length ? ' ' + words.without(p.left.join(', ')) : '');
  }

  async begin() {
    const text = this.field.value.trim(), like = this.place.like;
    if (this.sending) return;
    if (!text) { this.field.focus(); return; }
    if (commandIn(text)) {
      this.sending = true;
      try {
        const command = await this.complete.command(text);
        if (command && command.act !== 'send') { this.wrong.textContent = command.act ? words.notFirst(command.name) : words.unknown(command.name); return; }
      } catch (err) {
        this.wrong.textContent = words.commandsNot(err.message);
        return;
      } finally {
        this.sending = false;
      }
      if (this.gone) return;
    }
    // The same try has the same id, so that it begins once.
    if (this.tried !== like + '\n' + text) { this.tried = like + '\n' + text; this.id = api.newId(); this.files = this.complete.take(text); }
    this.sending = true;
    this.wrong.textContent = '';
    this.go.setAttribute('aria-disabled', 'true');
    this.go.textContent = words.starting;
    try {
      const { session_id: session } = await api.begin(like, text, this.id, this.files);
      draft = this.field.value = '';
      if (this.gone) return;
      this.say(words.begun);
      location.replace('#/c/' + encodeURIComponent(session));
    } catch (err) {
      if (!this.gone) this.wrong.textContent = err.message;
      this.complete.back(text, this.files); // what was named stays so when the text is changed
    } finally {
      this.sending = false;
      this.go.removeAttribute('aria-disabled');
      this.go.textContent = words.start;
    }
  }
}
