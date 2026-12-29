// Going back to before an earlier message: which one, what goes back, what
// that does, and a clear question before it is done.

import * as api from './api.js';
import { button, el, inPage } from './dom.js';
import { titleOf } from './list.js';
import { oneLine, printable } from './text.js';
import { words } from './words.js';

export class Back {
  constructor(main, store, id, { say, title, draft }) {
    Object.assign(this, { store, id, say, tellTitle: title, draft });
    this.name = el('h1', { class: 'any', dir: 'auto', tabindex: -1 });
    this.body = el('div', { class: 'talk goback' });
    main.replaceChildren(
      el('header', { class: 'top' }, inPage('/c/' + encodeURIComponent(id), { class: 'back', 'aria-label': words.back }, '←'), el('div', { class: 'names' }, this.name)),
      el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': words.goBack }, this.body));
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
    this.title = words.goBackTitle(titleOf(this.store.rows.get(this.id)));
    if (this.name.textContent !== this.title) this.name.textContent = this.title;
    this.tellTitle?.();
  }

  failed(err, again) {
    if (this.gone) return;
    this.body.replaceChildren(el('div', { class: 'note', role: 'alert' }, el('h2', {}, words.goBackNot), el('p', {}, err.message), button(words.tryAgain, again), this.got && button(words.otherMessage, () => this.list())));
    this.body.querySelector('button').focus();
  }

  wait(text) { this.body.replaceChildren(el('p', { class: 'wait', role: 'status' }, text)); }

  async load() {
    this.wait(words.goBackReading);
    try {
      this.got = await api.rewindable(this.id);
    } catch (err) {
      this.failed(err, () => this.load());
      return;
    }
    if (!this.gone) this.list();
  }

  list(from) {
    this.asked = undefined;
    const g = this.got, all = [...g.prompts].reverse();
    if (g.cannot || !all.length) {
      this.body.replaceChildren(el('div', { class: 'note' }, el('p', {}, g.cannot || words.goBackNone)));
      return;
    }
    const rows = new Map();
    this.body.replaceChildren(...[
      el('p', {}, words.goBackAbout),
      g.files_off && el('p', { class: 'dim' }, words.filesOff(g.files_off)),
      el('ul', {}, all.map((p) => {
        const files = p.files ? words.filesOf(p.files, p.insertions, p.deletions) : words.filesNone;
        const row = button('', () => this.look(p, p.can_restore_files ? 'both' : 'conversation'), 'prompt');
        row.append(el('span', { class: 'any', dir: 'auto' }, oneLine(p.text, 200)), el('small', {}, files));
        rows.set(p.task_id, row);
        return el('li', {}, row);
      })),
      g.can_undo && button(words.undoFiles, () => this.look(null, 'undo')),
    ].filter(Boolean));
    if (from) rows.get(from)?.focus();
  }

  // look asks what would happen, and shows it with the question.
  async look(p, scope) {
    this.wait(words.looking);
    const what = scope === 'undo' ? { undo: true } : { task_id: p.task_id, scope };
    let got;
    try {
      got = await api.rewind(this.id, { ...what, dry_run: true });
    } catch (err) {
      this.failed(err, () => this.look(p, scope));
      return;
    }
    if (this.gone) return;
    // An answer about the files alone does not say that it is the first message.
    if (got.conversation === 'new_session') p.first = true;
    const first = Boolean(p?.first), files = scope !== 'conversation';
    if (first && scope !== 'files' && p.can_restore_files) { this.look(p, 'files'); return; }
    const none = files && !got.restored.length && !got.deleted.length;
    const nothing = (first && scope !== 'files') || (none && scope !== 'both');
    const kinds = p && [['both', words.scopeBoth, p.can_restore_files && !first], ['conversation', words.scopeTalk, !first], ['files', words.scopeFiles, p.can_restore_files]];
    const title = el('h2', { tabindex: -1 }, p ? words.goBackAsk(oneLine(p.text, 120)) : words.undoAsk);
    const names = (head, list, kind) => list.length > 0 && el('details', {}, el('summary', {}, head(list.length)), el('ul', { class: 'paths' }, list.map((x) => el('li', {}, printable(kind ? x.path : x), kind && el('span', { class: 'dim' }, ' · ' + words.why(x.reason))))));
    this.body.replaceChildren(...[
      title,
      kinds && el('fieldset', { class: 'scopes' }, el('legend', {}, words.scope), kinds.map(([kind, text, can]) => {
        const input = el('input', { type: 'radio', name: 'scope', value: kind, checked: kind === scope, on: { change: () => this.look(p, kind) } });
        input.disabled = !can;
        return el('label', { class: 'pick' }, input, el('span', {}, text));
      })),
      p && !p.can_restore_files && p.reason && el('p', { class: 'dim' }, words.filesOff(p.reason)),
      first && el('p', {}, words.firstMessage),
      !first && (scope === 'both' || scope === 'conversation') && el('p', { class: 'loses' }, words.talkLost),
      files && (none ? el('p', {}, words.noFileBack) : el('p', { class: 'loses' }, words.filesLost)),
      files && names(words.putBack, got.restored),
      files && names(words.deleted, got.deleted),
      files && names(words.kept, got.kept, true),
      got.more > 0 && el('p', { class: 'dim' }, words.moreFiles(got.more)),
      el('div', { class: 'asks' }, button(words.keepIt, () => this.list(p?.task_id)), !nothing && button(p ? words.goBackDo : words.undoFiles, () => this.go(p, scope, what, got.tree), 'main-one')),
    ].filter(Boolean));
    const chosen = this.body.querySelector('input:checked');
    (this.asked === p && chosen ? chosen : title).focus({ preventScroll: true });
    this.asked = p;
  }

  async go(p, scope, what, tree) {
    this.wait(words.goingBack);
    let got;
    try {
      got = await api.rewind(this.id, { ...what, confirmed: true, ...(tree ? { tree } : {}) });
    } catch (err) {
      this.failed(err, () => this.look(p, scope));
      return;
    }
    if (got.input) this.draft(this.id, got.input);
    const changed = got.restored.length + got.deleted.length + (got.more || 0);
    const said = [got.conversation === 'cut' && words.talkCut, changed > 0 && words.filesBack(changed),
      got.failed.length > 0 && words.filesFailed(got.failed.map((f) => f.path).join(', ')), got.problem && words.talkNotCut(got.problem)].filter(Boolean).join(' ');
    this.say(said, true);
    if (this.gone) return;
    if (got.failed.length || got.problem) {
      this.failed({ message: said }, () => this.load());
      return;
    }
    if (got.conversation === 'cut') location.hash = '#/c/' + encodeURIComponent(this.id);
    else {
      if (p) this.got.can_undo = true;
      this.body.replaceChildren(el('p', { tabindex: -1 }, said || words.noFileBack), el('div', { class: 'asks' }, p && changed > 0 && button(words.undoFiles, () => this.look(null, 'undo')), inPage('/c/' + encodeURIComponent(this.id), {}, words.back)));
      this.body.querySelector('p').focus({ preventScroll: true });
    }
  }
}
