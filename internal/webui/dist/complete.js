// What the line offers while one writes: the files of the conversation's
// folder after an @, and the commands after a / that begins it. The list stands above the line; the arrow keys, Enter
// and Tab, or a tap choose, Escape puts it away.

import * as api from './api.js';
import { el } from './dom.js';
import { printable } from './text.js';
import { words } from './words.js';

const pause = 120; // ms after a letter, before it asks

// atWord is the word after an @ that ends at the caret, or null.
export function atWord(before) {
  const m = /(?:^|[\s([{<])@("[^"\n]*|'(?:[^'\n]|'\\'')*|[^\s"']*)$/.exec(before);
  return m && { from: before.length - m[1].length - 1, query: m[1].replace(/^["']/, '').replaceAll("'\\''", "'") };
}

// written is how the text names a file: in quotes when a part of it could be
// taken for the end, and as a shell has it when it has quotes itself.
export const written = (name) => (name.includes('"') ? `@'${name.replaceAll("'", "'\\''")}'` : /[\s'"`\\()[\]{}<>]|[.,;:?!]$/.test(name) ? `@"${name}"` : '@' + name);

// atCommand is what follows a / that begins the text, or null. A path is none.
export function atCommand(before) {
  const m = /^\/([^\s/]*)$/.exec(before);
  return m && { from: 0, query: m[1], command: true };
}

// commandIn is the command that a text begins with, or null: as the terminal
// has it, a path and a / before a sign are text.
export function commandIn(text) {
  const m = /^(\/[\p{L}\p{N}][^\s/]*)(?:\s+([^]*))?$/u.exec(text);
  return m && { name: m[1], args: (m[2] || '').trim() };
}

// fitting are the commands for what was typed, those that begin so first, and
// behind them what needs the terminal.
export function fitting(all, query) {
  const q = query.toLowerCase(), rank = (c) => {
    const names = [c.name, ...(c.aliases || [])].map((n) => n.slice(1).toLowerCase());
    if (!names.some((n) => n.includes(q))) return -1;
    return (c.act === 'terminal' ? 4 : 0) + (names.includes(q) ? 0 : names.some((n) => n.startsWith(q)) ? 1 : 2);
  };
  return all.map((c) => [rank(c), c]).filter(([r]) => r >= 0).sort((a, b) => a[0] - b[0]).map(([, c]) => c);
}

// typedWords are the words after an @ in text, as the server reads them.
export const typedWords = (text) => [...text.matchAll(/(?:^|[\s([{<])@(?:"([^"\n]+)"(#\d+(?:-\d+)?)?|'((?:[^'\n]|'\\'')+)'(#\d+(?:-\d+)?)?|([^\s"'`]+))/g)]
  .map((m) => (m[1] ? m[1] + (m[2] || '') : m[3] ? m[3].replaceAll("'\\''", "'") + (m[4] || '') : m[5].replace(/[.,;:?!)\]}>]+$/, ''))).filter(Boolean);
const bare = (text) => text.replace(/["'\\]/g, '');

let made = 0;

export class Complete {
  // where says which conversation, and whether it is for a new one there.
  // sends says whether Enter sends there.
  constructor(field, where, { say, sends = () => false }) {
    Object.assign(this, { field, where, say, sends });
    this.pasted = field.value ? [field.value] : []; // what was not typed here: its words name no file
    this.chosen = new Set();
    this.options = [];
    this.asked = 0;
    this.known = null; // { commands, off, at }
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
    const all = [...new Set(typedWords(text))].filter((w) => this.chosen.has(w) || !this.pasted.some((p) => bare(p).includes('@' + bare(w.replace(/#\d+(-\d+)?$/, '')))));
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

  // commands are those of this conversation; what was read stays good for a
  // while, as a skill can be added.
  async commands() {
    const { id, fresh } = this.where();
    if (this.known?.of !== id || Date.now() - this.known.at > 30000) {
      const got = await api.commands(id, fresh);
      this.known = { of: id, at: Date.now(), all: got.commands || [], off: !!got.off, problem: got.problem || '' };
    }
    return this.known;
  }

  // command is what the text runs: { name, args, act }, or null for a message.
  // An unknown one has no act.
  async command(text) {
    const typed = commandIn(text);
    if (!typed) return null;
    const { all, off } = await this.commands();
    if (off || /[:]|__/.test(typed.name) && !all.some((c) => c.name === typed.name)) return null; // an MCP server's
    const found = all.find((c) => c.name === typed.name) || all.find((c) => c.aliases?.includes(typed.name));
    return { ...typed, act: found?.act, name: found?.name || typed.name };
  }

  // tell says something about the line until one goes on writing.
  tell(text) {
    this.shut();
    this.show([], text);
    this.say(text, true);
  }

  look() {
    const { selectionStart: a, selectionEnd: b, value } = this.field;
    const word = a === b ? atWord(value.slice(0, a)) || atCommand(value.slice(0, a)) : null;
    if (value === '!' && a === 1) { this.tell(words.shellThere); return; }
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
    const wait = setTimeout(() => { if (turn === this.asked && this.node.hidden) this.show([], word.command ? words.commandsWait : words.offersWait); }, 500);
    let found = [], note = '';
    try {
      if (word.command) {
        const { all, off, problem } = await this.commands();
        found = off ? [] : fitting(all, word.query);
        note = off ? words.commandsOff : problem || (found.length ? '' : words.noCommand('/' + word.query));
      } else {
        const { id, fresh } = this.where();
        found = (await api.files(id, word.query, fresh)).files.map((name) => ({ name }));
        if (!found.length) note = word.query ? words.noFile(word.query) : words.noFiles;
      }
    } catch (err) {
      note = word.command ? words.commandsNot(err.message) : words.filesNot(err.message);
    }
    clearTimeout(wait);
    if (turn !== this.asked) return;
    this.word = word;
    this.show(found, note);
    this.say(note || (word.command ? words.commandsOffered : words.filesOffered)(found.length));
  }

  show(options, note) {
    this.options = options;
    this.note.textContent = note;
    this.note.hidden = !note;
    this.box.hidden = !options.length;
    this.box.replaceChildren(...options.map(({ name, act, does, hint, aliases }, i) => {
      const props = { id: `${this.id}-${i}`, role: 'option', on: { click: () => this.choose(i) } };
      if (act) return el('li', { ...props, class: 'told' }, el('span', { class: 'any' }, name, hint && el('i', {}, ' ' + printable(hint))), el('small', {}, printable(does || '') + (aliases?.length ? ` (${aliases.join(', ')})` : '') + (act === 'terminal' ? ' · ' + words.inTerminal : '')));
      const at = name.lastIndexOf('/', name.length - 2) + 1;
      return el('li', props,
        el('span', { class: 'any' }, printable(name.slice(at))), at > 0 && el('small', {}, printable(name.slice(0, at))));
    }));
    this.node.hidden = false;
    this.mark(options.length ? 0 : -1);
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
      const o = this.options[this.at];
      // As in the terminal, Enter runs the marked command and Tab writes it.
      if (o.act && e.key === 'Enter' && this.sends() && this.field.value.length === this.word.query.length + 1) {
        this.field.value = o.name;
        this.shut();
        return;
      }
      this.choose(this.at);
    } else {
      return;
    }
    e.preventDefault();
    e.stopImmediatePropagation(); // the line would send
  }

  choose(i) {
    const { name, act } = this.options[i], f = this.field, folder = name.endsWith('/');
    const quote = /["']/.exec(f.value[this.word.from + 1])?.[0], rest = f.value.slice(f.selectionEnd).replace(quote ? new RegExp('^' + quote) : /^$/, '');
    const text = (act ? name : written(name)) + (folder || /^\s/.test(rest) ? '' : ' ');
    const end = this.word.from + text.length - (folder && /["']$/.test(text) ? 1 : 0); // in a folder one goes on, inside the quotes
    f.value = f.value.slice(0, this.word.from) + text + rest;
    f.setSelectionRange(end, end);
    if (!act) this.chosen.add(name);
    f.focus({ preventScroll: true });
    this.shut();
    f.dispatchEvent(new Event('input', { bubbles: true })); // a folder offers what is in it
  }
}
