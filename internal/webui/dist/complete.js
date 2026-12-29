// What the line offers while one writes: the files of the conversation's
// folder after an @. The list stands above the line; the arrow keys, Enter
// and Tab, or a tap choose, Escape puts it away.

import * as api from './api.js';
import { el } from './dom.js';
import { printable } from './text.js';
import { words } from './words.js';

const pause = 120; // ms after a letter, before it asks

// atWord is the word after an @ that ends at the caret, or null.
export function atWord(before) {
  const m = /(?:^|[\s([{<])@("[^"\n]*|[^\s"]*)$/.exec(before);
  return m && { from: before.length - m[1].length - 1, query: m[1].replace(/^"/, '') };
}

// written is how the text names a file: in quotes when a part of it could be
// taken for the end.
export const written = (name) => (/[\s'"`\\()[\]{}<>]|[.,;:?!]$/.test(name) ? `@"${name}"` : '@' + name);

// typedWords are the words after an @ in text, as the server reads them.
export const typedWords = (text) => [...text.matchAll(/(?:^|[\s([{<])@(?:"([^"\n]+)"(#\d+(?:-\d+)?)?|([^\s"'`]+))/g)]
  .map((m) => (m[1] === undefined ? m[3].replace(/[.,;:?!)\]}>]+$/, '') : m[1] + (m[2] || ''))).filter(Boolean);

let made = 0;

export class Complete {
  // where says which conversation, and whether it is for a new one there.
  constructor(field, where, { say }) {
    Object.assign(this, { field, where, say });
    this.pasted = field.value ? [field.value] : []; // what was not typed here: its words name no file
    this.chosen = new Set();
    this.options = [];
    this.asked = 0;
    this.id = 'offers-' + ++made;
    this.box = el('ul', { class: 'offered', id: this.id, role: 'listbox', 'aria-label': words.offered });
    this.note = el('p', { class: 'dim' });
    this.node = el('div', { class: 'offers', hidden: true }, this.box, this.note);
    field.setAttribute('aria-autocomplete', 'list');
    field.setAttribute('aria-controls', this.id);
    field.addEventListener('input', () => this.look());
    field.addEventListener('click', () => this.look());
    field.addEventListener('keydown', (e) => this.key(e));
    field.addEventListener('blur', () => this.shut());
    field.addEventListener('paste', (e) => this.brought(e.clipboardData?.getData('text/plain')));
    field.addEventListener('drop', (e) => this.brought(e.dataTransfer?.getData('text/plain')));
    // A tap must not take the focus, or the keyboard of a phone goes away.
    this.node.addEventListener('pointerdown', (e) => e.preventDefault());
    this.node.addEventListener('mousedown', (e) => e.preventDefault());
  }

  // brought is a text that somebody else may have written.
  brought(text) { if (text) this.pasted.push(text.replaceAll('\r', '')); }

  // take gives the files that a person named in text, and forgets the rest.
  take(text) {
    const all = [...new Set(typedWords(text))].filter((w) => this.chosen.has(w) || !this.pasted.some((p) => p.replaceAll('"', '').includes('@' + w.replace(/#\d+(-\d+)?$/, ''))));
    this.pasted = [];
    this.chosen.clear();
    return all.slice(0, 100);
  }

  // back is a message that comes back into the line, with what take gave.
  back(text, files) {
    this.brought(text);
    for (const f of files || []) this.chosen.add(f);
  }

  shut() {
    this.asked++;
    clearTimeout(this.timer);
    this.options = [];
    this.at = -1;
    this.node.hidden = true;
    this.field.removeAttribute('aria-activedescendant');
  }

  look() {
    const { selectionStart: a, selectionEnd: b, value } = this.field;
    const word = a === b ? atWord(value.slice(0, a)) : null;
    if (!word || this.left === word.from) {
      if (!word) this.left = undefined;
      this.shut();
      return;
    }
    this.left = undefined;
    const turn = ++this.asked;
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.ask(word, turn), pause);
  }

  async ask(word, turn) {
    const wait = setTimeout(() => { if (turn === this.asked && this.node.hidden) this.show([], words.offersWait); }, 500);
    let names = [], note = '';
    try {
      const { id, fresh } = this.where();
      names = (await api.files(id, word.query, fresh)).files;
      if (!names.length) note = word.query ? words.noFile(word.query) : words.noFiles;
    } catch (err) {
      note = words.filesNot(err.message);
    }
    clearTimeout(wait);
    if (turn !== this.asked) return;
    this.word = word;
    this.show(names, note);
    this.say(note || words.filesOffered(names.length));
  }

  show(names, note) {
    this.options = names;
    this.note.textContent = note;
    this.note.hidden = !note;
    this.box.hidden = !names.length;
    this.box.replaceChildren(...names.map((name, i) => {
      const at = name.lastIndexOf('/', name.length - 2) + 1;
      return el('li', { id: `${this.id}-${i}`, role: 'option', on: { click: () => this.choose(i) } },
        el('span', { class: 'any' }, printable(name.slice(at))), at > 0 && el('small', {}, printable(name.slice(0, at))));
    }));
    this.node.hidden = false;
    this.mark(names.length ? 0 : -1);
  }

  mark(i) {
    this.at = i;
    [...this.box.children].forEach((n, at) => n.setAttribute('aria-selected', String(at === i)));
    if (i < 0) { this.field.removeAttribute('aria-activedescendant'); return; }
    this.field.setAttribute('aria-activedescendant', `${this.id}-${i}`);
    this.box.children[i].scrollIntoView({ block: 'nearest' });
  }

  key(e) {
    if (this.node.hidden || e.isComposing) return;
    const n = this.options.length;
    if (e.key === 'Escape') {
      this.left = this.word?.from;
      this.shut();
    } else if (n && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      this.mark((this.at + (e.key === 'ArrowDown' ? 1 : n - 1)) % n);
    } else if (n && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey && (e.key === 'Enter' || e.key === 'Tab')) {
      this.choose(this.at);
    } else {
      return;
    }
    e.preventDefault();
    e.stopImmediatePropagation(); // the line would send
  }

  choose(i) {
    const name = this.options[i], f = this.field, folder = name.endsWith('/');
    const rest = f.value.slice(f.selectionEnd).replace(f.value[this.word.from + 1] === '"' ? /^"/ : /^$/, '');
    const text = written(name) + (folder || /^\s/.test(rest) ? '' : ' ');
    const end = this.word.from + text.length - (folder && text.endsWith('"') ? 1 : 0); // in a folder one goes on, inside the quotes
    f.value = f.value.slice(0, this.word.from) + text + rest;
    f.setSelectionRange(end, end);
    this.chosen.add(name);
    f.focus({ preventScroll: true });
    this.shut();
    f.dispatchEvent(new Event('input', { bubbles: true })); // a folder offers what is in it
  }
}
