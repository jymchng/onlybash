// One conversation's name, model, effort and cost.

import * as api from './api.js';
import { button, el, inPage } from './dom.js';
import { titleOf } from './list.js';
import { oneLine, printable } from './text.js';
import { words } from './words.js';

// The effort goes with the next message, which begins a turn with it.
const efforts = {
  key: (id) => 'effort ' + id,
  get(id) { try { return sessionStorage.getItem(this.key(id)) || ''; } catch { return ''; } },
  set(id, level) { try { level ? sessionStorage.setItem(this.key(id), level) : sessionStorage.removeItem(this.key(id)); } catch { /* then it is not kept */ } },
};
export const chosenEffort = (id) => efforts.get(id);
export const effortSent = (id, level) => { if (level && efforts.get(id) === level) efforts.set(id, ''); };

// lookFirst is the part that the page opens at, after a command such as /model.
let first = '';
export const lookFirst = (part) => { first = part || ''; };

export class About {
  constructor(main, store, id, { say, title }) {
    Object.assign(this, { store, id, say, tellTitle: title });
    this.name = el('h1', { class: 'any', dir: 'auto', tabindex: -1 });
    this.body = el('div', { class: 'talk about' });
    main.replaceChildren(
      el('header', { class: 'top' }, inPage('/c/' + encodeURIComponent(id), { class: 'back', 'aria-label': words.back }, '←'), el('div', { class: 'names' }, this.name)),
      el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': words.about_ }, this.body));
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
    const row = this.store.rows.get(this.id);
    this.title = words.aboutTitle(row || !this.got ? titleOf(row) : titleOf({ session: this.got }));
    if (this.name.textContent !== this.title) this.name.textContent = this.title;
    this.tellTitle?.();
  }

  async load() {
    this.body.replaceChildren(el('p', { class: 'wait', role: 'status' }, words.aboutReading));
    try {
      this.got = await api.about(this.id);
    } catch (err) {
      if (this.gone) return;
      this.body.replaceChildren(el('div', { class: 'note', role: 'alert' }, el('h2', {}, words.aboutNotRead), el('p', {}, err.message), button(words.tryAgain, () => this.load())));
      return;
    }
    if (this.gone) return;
    this.draw();
    const g = this.got;
    this.body.replaceChildren(...[this.rename(), this.arrange(), !g.cannot_send && this.model(), !g.cannot_send && this.effort(), this.room(), this.cost(), !g.cannot_send && el('p', {}, inPage('/c/' + encodeURIComponent(this.id) + '/back', { class: 'button' }, words.goBack))].filter(Boolean));
    const part = first && this.body.querySelector(first);
    first = '';
    if (part) {
      part.scrollIntoView();
      part.focus({ preventScroll: true });
    }
  }

  // part is a form with one field, its button and a line that says how it went.
  part(title, field, label, act) {
    const id = field.getAttribute('id'), told = el('p', { class: 'told', role: 'status' });
    const send = el('button', { type: 'submit', class: 'button' }, label);
    const tell = (text, wrong = false) => { told.className = wrong ? 'told wrong' : 'told'; told.textContent = text; };
    let busy = false;
    const go = async (again) => {
      if (busy) return;
      busy = true;
      send.setAttribute('aria-disabled', 'true');
      tell(words.saving);
      try {
        tell(await act(again));
      } catch (err) {
        if (err.code === 'confirm_required' && !again) {
          tell(printable(err.message), true);
          told.append(' ', button(words.confirm, () => { go(true); send.focus(); }));
          told.querySelector('button').focus();
        } else {
          tell(words.notSaved(err.message), true);
        }
      } finally {
        busy = false;
        send.removeAttribute('aria-disabled');
      }
    };
    return el('form', { on: { submit: (e) => { e.preventDefault(); go(false); } } }, el('h2', {}, el('label', { for: id }, title)), el('div', { class: 'one' }, field, send), told);
  }

  rename() {
    const field = el('input', { id: 'name', class: 'field', type: 'text', dir: 'auto', autocomplete: 'off', enterkeyhint: 'done', placeholder: words.nameless });
    field.value = this.got.title || '';
    return this.part(words.name, field, words.rename, async () => {
      const { title } = await api.rename(this.id, field.value);
      this.got.title = field.value = title;
      const row = this.store.rows.get(this.id);
      if (row?.session) row.session.title = title;
      this.store.tell('list');
      this.draw();
      return title ? words.renamed : words.nameGone;
    });
  }

  // arrange pins it on top of the list, or takes it out of the list. That
  // deletes nothing.
  arrange() {
    const told = el('p', { class: 'told', role: 'status' });
    const one = (field, on, off, did, undid) => {
      const node = button('', async () => {
        node.setAttribute('aria-disabled', 'true');
        told.className = 'told';
        told.textContent = words.saving;
        try {
          const now = await api.arrange(this.id, { [field]: !this.got[field] }), row = this.store.rows.get(this.id);
          Object.assign(this.got, now);
          if (row) row.session = { ...row.session, ...now };
          this.store.tell('list');
          told.textContent = now[field] ? did : undid;
        } catch (err) {
          told.className = 'told wrong';
          told.textContent = words.notSaved(err.message);
        }
        node.removeAttribute('aria-disabled');
        node.textContent = this.got[field] ? off : on;
      });
      node.textContent = this.got[field] ? off : on;
      return node;
    };
    return el('div', {}, el('h2', {}, words.inList), el('div', { class: 'one' }, one('pinned', words.pin, words.unpin, words.pinnedNow, words.unpinnedNow), one('archived', words.archive, words.unarchive, words.archivedNow, words.unarchivedNow)),
      told, el('p', { class: 'dim' }, words.archiveAbout));
  }

  model() {
    const g = this.got, all = [...new Set([g.model, ...g.models].filter(Boolean))];
    if (all.length < 2) return el('div', {}, el('h2', {}, words.model), el('p', {}, oneLine(g.model || words.notKnownModel, 200)), g.no_models && el('p', { class: 'wrong' }, g.no_models), el('p', { class: 'dim' }, words.modelElsewhere));
    const field = pick('model', all.map((m) => [m, oneLine(m, 200)]), g.model);
    const form = this.part(words.model, field, words.use, async (confirmed) => {
      const got = await api.setModel(this.id, field.value, confirmed);
      g.model = got.model;
      const was = this.effortForm; // the settings can allow this one less
      was?.replaceWith(this.effort());
      return [words.modelSet(oneLine(got.model, 200)), ...(got.messages || []).map(printable)].join(' ');
    });
    form.append(el('p', { class: 'dim' }, words.modelElsewhere));
    return form;
  }

  effort() {
    const g = this.got;
    if (g.effort_fixed) return this.effortForm = el('div', {}, el('h2', {}, words.effort), el('p', {}, words.effortFixed(g.effort)));
    const all = [['auto', words.effortAuto], ...levels(g, g.model)], has = (level) => all.some(([l]) => l === level);
    const now = [chosenEffort(this.id), g.effort, 'auto'].find((level) => level && has(level));
    const field = pick('effort', all, now);
    const form = this.part(words.effort, field, words.use, async () => {
      efforts.set(this.id, field.value === (g.effort || 'auto') ? '' : field.value);
      return words.effortSet;
    });
    form.append(el('p', { class: 'dim' }, words.effortAbout));
    this.effortForm = form;
    return form;
  }

  // room is what fills the context, as /context has it.
  room() {
    const c = this.got.context;
    if (!c) return null;
    const n = (tokens) => tokens.toLocaleString('en'), limit = c.compacts || c.window;
    return el('div', { class: 'room', tabindex: -1 }, el('h2', {}, words.context), el('dl', {}, [[words.inUse, limit ? words.of(n(c.tokens), n(limit), Math.round(c.tokens * 100 / limit)) : n(c.tokens)],
      ...(c.parts || []).map((p) => [p.name, n(p.tokens)])].map(([name, value]) => el('div', {}, el('dt', {}, name), el('dd', {}, value)))),
      el('p', { class: 'dim' }, c.compacts ? words.contextAbout : words.contextGuess));
  }

  cost() {
    const c = this.got.cost, rows = [[words.turns, c.turns.toLocaleString('en')], [words.tokens, c.tokens.toLocaleString('en')], [words.price, c.usd === undefined ? words.noPrice : words.dollars(c.usd)]];
    return el('div', {}, el('h2', {}, words.cost), el('dl', {}, rows.map(([name, value]) => el('div', {}, el('dt', {}, name), el('dd', {}, value)))),
      c.usd !== undefined && c.unpriced > 0 && el('p', { class: 'dim' }, words.unpriced(c.unpriced)), el('p', { class: 'dim' }, words.costAbout));
  }
}

// levels are the efforts to choose from: what the settings allow the model.
export function levels(got, model) {
  const most = got.efforts.indexOf(got.most?.[model]);
  return (most < 0 ? got.efforts : got.efforts.slice(0, most + 1)).map((e) => [e, words.efforts[e] ? `${e}: ${words.efforts[e]}` : e]);
}

export function pick(id, all, now) {
  const node = el('select', { id, class: 'field' }, all.map(([value, text]) => el('option', { value }, text)));
  node.value = now;
  return node;
}
