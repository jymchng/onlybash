// A new conversation, in a folder where the person had one in a terminal.

import { levels, pick as choice } from './about.js';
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
    this.with = el('details', { class: 'with', hidden: true });
    this.wrong = el('p', { class: 'wrong', role: 'alert' });
    this.go = el('button', { type: 'submit', class: 'button main-one' }, words.start);
    this.field.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.isComposing && (e.ctrlKey || e.metaKey)) { e.preventDefault(); this.begin(); }
    });
    this.body.replaceChildren(el('form', { on: { submit: (e) => { e.preventDefault(); this.begin(); } } },
      el('fieldset', {}, el('legend', {}, words.folder), list.map(pick)),
      this.about, el('label', { for: 'first' }, words.firstMessage), this.complete.node, this.field, this.with, this.wrong, this.go));
    this.chosen(list[at]);
  }

  chosen(p) {
    this.place = p;
    this.model = this.effort = null;
    this.choices(p);
    this.about.textContent = words.begins(p.mode) + (p.left?.length ? ' ' + words.without(p.left.join(', ')) : '');
  }

  // choices are the model and the effort that it begins with.
  async choices(p) {
    this.with.hidden = true;
    let got;
    try { got = await api.about(p.like, true); } catch { return; } // it begins with what the folder has
    if (this.gone || this.place !== p) return;
    const all = [...new Set([got.model, ...got.models].filter(Boolean))], name = el('span', {});
    this.model = choice('model', all.map((m) => [m === got.model ? '' : m, oneLine(m, 200)]), got.model ? '' : all[0]);
    this.effort = choice('effort', [], '');
    const offer = () => { // a model can have a limit of its own
      const was = this.effort.value, all = [['', words.effortUsual], ...levels(got, this.model.value || got.model)];
      this.effort.replaceChildren(...all.map(([value, text]) => el('option', { value }, text)));
      this.effort.value = all.some(([level]) => level === was) ? was : '';
    };
    offer();
    this.model.addEventListener('change', offer);
    const tell = () => { name.textContent = [this.model.selectedOptions[0]?.textContent, this.effort.value].filter(Boolean).join(' · '); };
    for (const f of [this.model, this.effort]) f.addEventListener('change', tell);
    tell();
    this.with.replaceChildren(el('summary', {}, words.beginsWith, ' ', name),
      all.length > 1 && el('label', { for: 'model' }, words.model), all.length > 1 && this.model, el('label', { for: 'effort' }, words.effort), this.effort);
    this.with.hidden = false;
  }

  async begin() {
    const text = this.field.value.trim(), like = this.place.like, model = this.model?.value || '', effort = this.effort?.value || '', what = [like, model, effort, text].join('\n');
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
    if (this.tried !== what) { this.tried = what; this.id = api.newId(); this.files = this.complete.take(text); }
    this.sending = true;
    this.wrong.textContent = '';
    this.go.setAttribute('aria-disabled', 'true');
    this.go.textContent = words.starting;
    try {
      const { session_id: session } = await api.begin(like, text, this.id, this.files, model, effort);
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
