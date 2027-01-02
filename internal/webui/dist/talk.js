// One conversation: what was said, live while a turn runs, and the line to
// write in. Entries come in windows of 200, the newest first. They stand in
// parts, and one out of sight costs the browser nothing (.part in app.css).

import { chosenEffort, effortSent } from './about.js';
import * as api from './api.js';
import { Complete, commandIn } from './complete.js';
import { button, el, inPage } from './dom.js';
import { fromEntries, stateWords, toolAbout, toolEnded, toolName, working } from './entries.js';
import { titleOf } from './list.js';
import { markdown, settled } from './markdown.js';
import { Pictures, giveBack, sendAnew, thumbs, upload } from './pictures.js';
import { Plan } from './plan.js';
import { question } from './question.js';
import { run } from './run.js';
import { count, folder, oneLine, plainOutput, printable, took } from './text.js';
import { words } from './words.js';

const windowSize = 200;
const grows = CSS.supports('field-sizing', 'content'); // the line, by itself
const most = 20000; // characters of an output that are shown at once

const drafts = {
  get(id) { try { return sessionStorage.getItem('draft ' + id) || ''; } catch { return ''; } },
  set(id, text) { try { text ? sessionStorage.setItem('draft ' + id, text) : sessionStorage.removeItem('draft ' + id); } catch { /* it stays in the line */ } },
};

// draftFor puts a text into a conversation's line, before what is there.
export const draftFor = (id, text) => drafts.set(id, [text, drafts.get(id)].filter(Boolean).join('\n'));

export class Talk {
  constructor(main, store, id, { lost, say, title }) {
    Object.assign(this, { main, store, id, lost, say, tellTitle: title });
    this.gone = false;
    this.title = titleOf(store.rows.get(id));
    this.running = null; // the task that works now
    this.sending = 0;
    this.ended = new Set(); // tasks whose end was drawn: older news of them can still come
    this.asides = new Map(); // what was asked beside the conversation: its node → how to stop it
    this.askedAside = [];
    this.unread = new Map(); // message id → its bubble, until the turn reads it
    this.cards = new Map(); // approval id → its card
    this.build();
    this.onAsks = () => this.drawAsks();
    this.onList = () => this.drawTop();
    this.onTask = (e) => this.heardOf(e.detail);
    this.onAgain = () => this.load();
    store.addEventListener('asks', this.onAsks);
    store.addEventListener('list', this.onList);
    store.addEventListener('task', this.onTask);
    store.addEventListener('again', this.onAgain);
    this.load();
  }

  close() {
    this.gone = true;
    this.endStream?.();
    this.plan.close();
    this.sizes.disconnect();
    for (const stop of this.asides.values()) stop.abort();
    clearInterval(this.clock);
    cancelAnimationFrame(this.frame);
    for (const c of this.cards.values()) c.close();
    const waits = [...this.unread.values()].filter((u) => u.waits);
    drafts.set(this.id, [...waits.map((u) => u.text), this.field.value].filter(Boolean).join('\n'));
    for (const u of waits) giveBack(this.id, u.pictures);
    this.store.removeEventListener('asks', this.onAsks);
    this.store.removeEventListener('list', this.onList);
    this.store.removeEventListener('task', this.onTask);
    this.store.removeEventListener('again', this.onAgain);
  }

  build() {
    this.name = el('h1', { class: 'any', dir: 'auto', tabindex: -1 });
    this.under = el('p');
    this.talk = el('div', { class: 'talk' });
    this.scroll = el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': 'What was said', on: { scroll: () => this.scrolled() } }, this.talk, this.within = el('div', { class: 'within' }));
    this.down = button(words.newest, () => { this.toEnd(); this.scroll.focus({ preventScroll: true }); }, 'down', { hidden: true });
    this.asks = el('div');
    this.sizes = new ResizeObserver(() => this.look());
    for (const n of [this.scroll, this.talk]) this.sizes.observe(n);
    this.words = el('span', { class: 'words' });
    this.stopButton = button('Stop', () => this.stop());
    this.state = el('div', { class: 'state', hidden: true }, el('span', { class: 'dot' }), this.words, this.stopButton);
    this.plan = new Plan(this.id);
    this.field = el('textarea', { id: 'line', rows: 1, dir: 'auto', 'aria-label': 'Message', placeholder: 'Write a message', enterkeyhint: 'enter' });
    this.field.value = drafts.get(this.id);
    this.pictures = new Pictures(this.id, { changed: () => this.grow(), problem: (text) => { this.news(text, 'failed'); this.say(text, true); } });
    this.field.addEventListener('paste', (e) => this.pictures.pasted(e));
    this.complete = new Complete(this.field, () => ({ id: this.id }), { say: this.say, sends: () => matchMedia('(any-pointer: fine)').matches });
    this.sendButton = el('button', { type: 'submit', class: 'button main-one' }, 'Send');
    this.line = el('form', { class: 'line', on: { submit: (e) => { e.preventDefault(); this.send(); } } }, this.pictures.input, this.pictures.button, this.field, this.sendButton);
    this.cannot = el('p', { class: 'cannot', hidden: true });
    this.field.addEventListener('input', () => this.grow());
    this.field.addEventListener('keydown', (e) => {
      // With a real keyboard Enter sends; under a thumb it is a new line.
      if (e.key !== 'Enter' || e.isComposing || e.shiftKey || e.altKey) return;
      if (e.ctrlKey || e.metaKey || matchMedia('(any-pointer: fine)').matches) {
        e.preventDefault();
        this.send();
      }
    });
    this.foot = el('div', { class: 'foot' }, this.down, this.asks, this.state, this.pictures.row, this.complete.node, this.line, this.cannot);
    this.main.replaceChildren(
      el('header', { class: 'top' }, inPage('/', { class: 'back', 'aria-label': 'All conversations' }, '←'), el('div', { class: 'names' }, this.name, this.under), inPage(`/c/${encodeURIComponent(this.id)}/changes`, { class: 'side' }, words.changes),
        inPage(`/c/${encodeURIComponent(this.id)}/about`, { class: 'side more', 'aria-label': words.about_, title: words.about_ }, el('span', { 'aria-hidden': 'true' }, '⋯'))),
      this.scroll, this.plan.node, this.foot);
    this.drawTop();
    this.grow();
  }

  focus() { this.name.focus({ preventScroll: true }); }

  grow() {
    if (!grows) {
      this.field.style.height = 'auto';
      this.field.style.height = this.field.scrollHeight + 2 + 'px';
    }
    this.sendButton?.setAttribute('aria-disabled', String(!this.pictures.list.length && !this.field.value.trim() || !!this.pictures.reading));
  }

  // drawLine: a question takes the line's place, as in the terminal, unless
  // something is being written there.
  drawLine() {
    const busy = document.activeElement === this.field || this.field.value.trim() || this.pictures.list.length > 0;
    this.line.hidden = !!this.session?.cannot_send || (this.cards.size > 0 && !busy);
    this.pictures.row.hidden = this.line.hidden || !this.pictures.list.length;
    if (!this.line.hidden) this.grow();
  }

  drawTop() {
    const row = this.store.rows.get(this.id), s = this.session || row?.session, task = row?.task || this.newest;
    const title = titleOf({ session: row?.session?.title ? row.session : s, task });
    if (this.name.textContent !== title) this.name.textContent = title;
    this.title = title;
    const waits = this.store.asksOf(this.id).length > 0;
    const under = [folder(task?.metadata?.project_dir), s?.branch && oneLine(s.branch, 60), task && stateWords(task.state, waits)[0]].filter(Boolean).join(' · ');
    if (this.under.textContent !== under) this.under.textContent = under;
    this.tellTitle?.();
  }

  // load reads the newest window and goes on with the turn that runs. What is
  // not yet sent stays.
  async load() {
    const turn = this.turn = (this.turn || 0) + 1;
    this.endStream?.();
    this.endStream = null;
    if (!this.now) this.talk.replaceChildren(el('p', { class: 'wait live' }, 'Reading the conversation…'));
    let page, task, session;
    try {
      [session, task] = await Promise.all([api.session(this.id), api.tasks({ session_id: this.id, roots: true, order: 'desc', limit: 1 }).then((t) => t.tasks?.[0])]);
      page = await api.transcript(this.id, { tail: windowSize }).catch((err) => {
        if (err.status === 404 && task) return { entries: [], total: 0, offset: 0 }; // its first turn begins
        throw err;
      });
    } catch (err) {
      if (this.gone || turn !== this.turn) return;
      if (err.offline) setTimeout(() => { if (!this.gone && turn === this.turn) this.load(); }, 3000);
      const gone = err.status === 404;
      this.talk.replaceChildren(el('div', { class: 'note live' }, el('h2', {}, gone ? 'This conversation is not here any more' : 'The conversation could not be read'),
        el('p', {}, err.message), gone ? inPage('/', {}, 'All conversations') : button('Try again', () => this.load())), ...[...this.unread.values()].map((u) => u.node));
      this.now = null;
      return;
    }
    if (this.gone || turn !== this.turn) return;
    this.session = session;
    this.newest = task; // the list may not have read this conversation
    this.calls = new Map(); // call id → its row
    this.results = new Map(); // results whose call is in an older window
    this.answer = this.group = null;
    this.drew = false;
    this.finish(null);
    this.plan.turn();
    this.offset = page.offset || 0;
    const kept = [...this.asides.keys(), ...[...this.unread.values()].map((u) => u.node)];
    const last = page.entries.at(-1);
    this.known = last ? Date.parse(last.timestamp) || 0 : 0;
    this.last = page.entries.filter((e) => e.role === 'user').slice(-3);
    this.now = part(0);
    this.talk.replaceChildren(this.now);
    this.now.classList.add('now');
    this.earlier = this.offset > 0 ? button('', () => this.loadEarlier(), 'plain earlier') : null;
    if (this.earlier) this.talk.prepend(this.earlier);
    this.nameEarlier();
    this.draw(fromEntries(page.entries), this.now);
    this.closeGroup();
    if (!page.entries.length && !(task && working(task.state))) this.now.append(el('p', { class: 'wait live' }, 'Nothing was said here yet.'));
    this.now.append(...kept);
    this.cannot.hidden = !session.cannot_send;
    this.cannot.textContent = session.cannot_send || '';
    this.drawLine();
    this.drawTop();
    if (task) {
      if (working(task.state)) this.attach(task, page.entries.some((e) => e.task_id === task.task_id));
      else if (task.state === 'FAILED' && task.error) this.news(task.error, 'failed');
      this.seen = task.task_id;
    }
    this.drawAsks();
    this.plan.read();
    this.toEnd();
    this.sendEarly();
  }

  nameEarlier() {
    if (this.earlier) this.earlier.textContent = count(this.offset, 'earlier entry', 'earlier entries');
  }

  async loadEarlier() {
    if (!this.earlier || this.busy) return;
    this.busy = true;
    this.waitEarlier = 0;
    const turn = this.turn, from = Math.max(0, this.offset - windowSize), had = document.activeElement === this.earlier;
    this.earlier.textContent = 'Reading earlier entries…';
    try {
      const page = await api.transcript(this.id, { offset: from, limit: this.offset - from });
      if (this.gone || turn !== this.turn) return;
      const older = part(page.entries.length), live = [this.answer, this.group];
      this.answer = this.group = null;
      this.draw(fromEntries(page.entries), older);
      this.closeGroup();
      [this.answer, this.group] = live;
      // What is in view stays where it is.
      const anchor = this.earlier.nextElementSibling, before = anchor?.getBoundingClientRect().top;
      this.scroll.classList.add('adds'); // the browser would do it a second time
      this.earlier.after(older);
      if (anchor) this.scroll.scrollTop += anchor.getBoundingClientRect().top - before;
      requestAnimationFrame(() => this.scroll.classList.remove('adds'));
      this.offset = from;
      if (from === 0) {
        this.earlier.remove();
        this.earlier = null;
        if (had) this.scroll.focus({ preventScroll: true });
      }
    } catch (err) {
      this.say('Earlier entries could not be read. ' + err.message, true);
      this.waitEarlier = Date.now() + 5000;
    } finally {
      this.busy = false;
      this.nameEarlier();
      // Somebody can be at the top already, and then no scrolling tells.
      requestAnimationFrame(() => { if (!this.gone && turn === this.turn) this.scrolled(); });
    }
  }

  // --- drawing ---

  draw(items, out) {
    for (const i of items) {
      if (i.kind === 'you') {
        this.closeGroup();
        out.append(this.you(i.text, i.files));
      } else if (i.kind === 'answer') {
        this.closeGroup();
        out.append(el('div', { class: 'answer' }, el('h2', { class: 'unseen' }, 'OnlyBash'), markdown(i.text)));
      } else if (i.kind === 'news') {
        this.closeGroup();
        out.append(this.newsRow(i.text, i.state, i.detail));
      } else if (i.kind === 'call') {
        const early = this.results.get(i.id);
        const row = this.tool(i.id, i.tool, toolAbout(i.tool, i.args), out);
        if (early) { // its result stands in the window after this one
          early.node.remove();
          this.results.delete(i.id);
          row.end(early.result);
        }
      } else if (i.kind === 'result') {
        const row = this.calls.get(i.id);
        if (row) row.end(i);
        else {
          const alone = this.tool(i.id + ' result', i.tool || 'Tool', { about: i.summary, whole: '' }, out);
          alone.end(i);
          this.closeGroup();
          if (i.id) this.results.set(i.id, { node: alone.node.closest('.tools') || alone.node, result: i });
        }
      }
    }
  }

  you(text, files = []) {
    return el('div', { class: 'you' }, el('div', { class: 'any', dir: 'auto' }, el('h2', { class: 'unseen' }, 'You'), printable(text)),
      files.length > 0 && el('p', { class: 'files' }, printable(files.join('\n'))));
  }

  newsRow(text, state = '', detail = '') {
    const node = el('div', { class: 'news' + (state === 'failed' ? ' failed' : state === 'stopped' || state === 'warn' ? ' warn' : '') });
    if (detail) node.append(el('details', {}, el('summary', {}, printable(text)), el('p', { class: 'words' }, printable(detail))));
    else node.append(printable(text));
    return node;
  }

  news(text, state, detail) {
    this.closeGroup();
    this.append(this.newsRow(text, state, detail));
  }

  // tool adds the row of a call. Calls that follow each other are folded into
  // one line that counts them.
  tool(id, tool, about, out) {
    const name = toolName(tool), result = el('span');
    const what = el('span', { class: 'what' }, el('b', {}, name), ' ', about.about, result);
    const body = el('div', { class: 'body' });
    const node = el('details', { class: 'tool runs' }, el('summary', {}, what), body);
    const row = { node, name, about: about.about, result: null, failed: false };
    const fill = () => {
      if (!node.open) return;
      body.replaceChildren(
        ...(about.whole ? [el('h3', {}, 'Call'), long(about.whole)] : []),
        ...(row.result ? [el('h3', {}, 'Result'), long(row.result.output || 'No output')] : [el('p', { class: 'dim' }, 'No result yet.')]));
    };
    node.addEventListener('toggle', fill); // only what is opened is built
    row.end = (r) => {
      row.result = r;
      row.failed = r.failed;
      node.classList.remove('runs');
      node.classList.toggle('failed', r.failed);
      result.textContent = r.summary && r.summary !== about.about ? ' · ' + r.summary : '';
      row.tail?.remove();
      row.group?.draw();
      fill();
    };
    if (id) this.calls.set(id, row);
    const g = this.group;
    if (!g) {
      this.group = { rows: [row], node, draw() {} };
      out.append(node);
    } else {
      if (g.rows.length === 1) this.fold(g);
      g.rows.push(row);
      g.inner.append(node);
      g.draw();
    }
    row.group = this.group;
    return row;
  }

  fold(g) {
    const what = el('span', { class: 'what' }), first = g.node;
    g.inner = el('div');
    g.node = el('details', { class: 'tools' }, el('summary', {}, what), g.inner);
    first.replaceWith(g.node);
    g.inner.append(first);
    g.draw = () => {
      const failed = g.rows.filter((r) => r.failed).length, runs = g.rows.find((r) => !r.result), last = runs || g.rows.at(-1);
      what.replaceChildren(el('b', {}, count(g.rows.length, 'call', 'calls')), failed ? `, ${failed} failed` : '', el('span', {}, ` · ${last.name} ${last.about}`));
      g.node.classList.toggle('failed', failed > 0 && !runs);
      g.node.classList.toggle('runs', !!runs && g === this.group);
    };
  }

  closeGroup() {
    const g = this.group;
    this.group = null;
    g?.draw();
  }

  // append puts a node behind the others, but before messages nobody read yet.
  append(node) {
    const from = this.at(), first = [...this.unread.values()].find((u) => u.node.isConnected);
    first ? first.node.before(node) : this.room().append(node);
    this.follow(from);
  }

  // room is the part that still grows. A full one is left as it is. There is
  // none before the conversation is read.
  room() {
    if (!this.now) return this.talk;
    if (this.now.childElementCount >= 100) {
      this.now.classList.remove('now');
      this.now.style.setProperty('--tall', this.now.offsetHeight + 'px');
      this.now = part(0);
      this.now.classList.add('now');
      this.talk.append(this.now);
    }
    return this.now;
  }

  atEnd() { return this.scroll.scrollHeight - this.scroll.scrollTop - this.scroll.clientHeight < 80; }
  // at is where the view is before something is added: 'ask' at the beginning
  // of a long question, where its end is in the window when that or most of the
  // question is in view otherwise, 'end' at the newest, or '' where somebody went.
  at() {
    if (!this.within.firstChild) return this.atEnd() ? 'end' : '';
    const top = this.askAt(), high = this.scroll.clientHeight, end = this.askEnd();
    if (Math.abs(top - this.askRoom()) < 4) return 'ask';
    return top < high / 2 || end < this.scroll.getBoundingClientRect().top + high + 80 ? end : '';
  }
  // toEnd goes to the newest, or to the beginning of a long question that
  // waits: its choices are behind its text.
  toEnd() {
    const go = () => {
      if (this.within.firstChild) this.scroll.scrollTop += this.askAt() - this.askRoom();
      else this.scroll.scrollTop = this.scroll.scrollHeight;
    };
    go();
    const put = this.scroll.scrollTop;
    // Heights of what was never drawn are guesses until it is.
    requestAnimationFrame(() => { if (!this.gone && (!this.within.firstChild || this.scroll.scrollTop === put || this.at() === 'ask')) go(); });
    this.down.hidden = true;
    this.look(true);
  }
  // hold puts the end of a long question back to where it was in the window: a
  // finger may be on its way to a choice.
  hold(was) {
    const go = () => { this.scroll.scrollTop += this.askEnd() - was; };
    go();
    const put = this.scroll.scrollTop;
    requestAnimationFrame(() => { if (!this.gone && this.within.firstChild && this.scroll.scrollTop === put) { go(); this.look(true); } });
    this.look(true);
    this.offerEnd();
  }
  // look tells a long question when its choices moved in the window, and not by
  // the scrolling of the person, or also by that if all is set.
  look(all) {
    const c = [...this.cards.values()][0], last = c && this.within.contains(c.card) && [...c.card.querySelectorAll('button')].at(-1);
    if (!last) { this.choices = null; return; }
    const was = this.choices, top = last.getBoundingClientRect().top, height = this.scroll.clientHeight, within = top + this.scroll.scrollTop;
    const far = was && Math.abs(top - was.top) > 3, laidOut = was && (Math.abs(within - was.within) > 1 || height !== was.height);
    if (far && (all || laidOut)) c.moved();
    // Small steps add up.
    this.choices = { top: was && !far ? was.top : top, height, within };
  }
  // follow is behind a change: from is what at() said before it.
  follow(from) {
    if (from === 'ask') this.toEnd();
    else if (typeof from === 'number') this.hold(from);
    else if (from) this.scroll.scrollTop = this.scroll.scrollHeight;
    else this.offerEnd();
  }
  askRoom() { return Math.min(96, this.scroll.clientHeight / 6); } // above a long question, for the end of what came before
  // askAt is how far below the top of the view a long question begins.
  askAt() { return this.within.getBoundingClientRect().top - this.scroll.getBoundingClientRect().top; }
  askEnd() { return this.within.getBoundingClientRect().bottom; }
  offerEnd() {
    const asks = !!this.within.firstChild;
    this.down.textContent = asks ? words.toQuestion : words.newest;
    this.down.hidden = asks ? this.askAt() < this.scroll.clientHeight - 44 : this.atEnd();
  }
  scrolled() {
    this.look();
    if (this.atEnd()) this.down.hidden = true;
    else if (this.running || this.within.firstChild) this.offerEnd();
    if (this.earlier && this.scroll.scrollTop < 600 && !(this.waitEarlier > Date.now())) this.loadEarlier();
  }

  // --- the turn that runs ---

  // heardOf is a task's news: perhaps a turn that another device started.
  heardOf(task) {
    if (task.session_id !== this.id || this.gone) return;
    if (this.sending) { this.later = task; return; }
    if (!this.now || this.running?.task_id === task.task_id || this.ended.has(task.task_id)) return;
    if (working(task.state)) this.attach(task, this.seen === task.task_id);
    else if (this.seen !== task.task_id && !this.running) this.load(); // it began and ended meanwhile
  }

  attach(task, drawn) {
    this.endStream?.();
    this.running = task;
    this.seen = task.task_id;
    this.began = Date.parse(task.started_at || task.created_at) || Date.now();
    this.closeGroup();
    // An answer that the transcript has already is not to come once more.
    this.wrote = drawn && !!this.now?.lastElementChild?.classList.contains('answer');
    if (!drawn && task.input) this.append(this.you(task.input));
    this.plan.turn();
    this.status('Working');
    clearInterval(this.clock);
    this.clock = setInterval(() => this.status(), 1000);
    this.endStream = api.events(task.task_id, {
      state: this.lost, event: (e) => this.event(e),
      failed: (err) => { this.finish(null); if (err.status !== 401) this.news(err.message, 'failed'); },
    });
  }

  status(text) {
    if (text) this.doing = text;
    this.state.hidden = !this.running;
    if (this.running) this.words.textContent = this.cards.size ? 'Waits for your answer' : `${this.doing} · ${took(Date.now() - this.began)}`;
  }

  finish(words) {
    if (words && this.running) this.ended.add(this.running.task_id);
    this.endStream?.();
    this.endStream = null;
    this.running = null;
    this.stopButton.removeAttribute('aria-disabled');
    clearInterval(this.clock);
    this.state.hidden = true;
    this.endAnswer();
    this.closeGroup();
    if (words) {
      this.plan.turn();
      this.plan.read();
      for (const [id, u] of this.unread) if (u.queued) this.notRead(id, u);
      this.sendWaiting();
      this.say(words);
      this.drawTop();
    }
  }

  // event draws one event. What the transcript already showed is left out:
  // both have the server's time.
  event(e) {
    const d = e.data || {}, old = Date.parse(e.at) <= this.known;
    switch (e.type) {
      case 'events.gap':
        this.known = Math.max(this.known, Date.parse(e.at) || 0);
        if (this.drew) { this.drew = false; this.load(); return true; }
        return;
      case 'model.delta':
        if (!old) this.delta(String(d.display ?? d.text ?? ''), d.turn); // display: what a MessageDisplay hook made of it
        this.status('Writing');
        return;
      case 'model.restart':
        this.answer?.node.remove();
        this.answer = null;
        return;
      case 'turn.start':
        this.status('Working');
        return;
      case 'tool.start':
        this.status(`${toolName(d.tool)} runs`);
        if (old || d.tool === 'todo_write' || this.calls.has(d.tool_call_id)) return;
        this.endAnswer();
        this.drew = true;
        {
          const from = this.at(), hold = document.createDocumentFragment(), alone = !this.group;
          this.tool(d.tool_call_id, d.tool, toolAbout(d.tool, d.arguments, d.command), hold);
          if (alone) this.append(hold);
          this.follow(from);
        }
        return;
      case 'tool.output': {
        const row = this.calls.get(d.tool_call_id);
        if (!row || row.result) return;
        const from = this.at(), text = plainOutput(Array.isArray(d.tail) ? d.tail.join('\n') : d.tail);
        row.tail ||= el('p', { class: 'tail' });
        row.tail.textContent = text;
        (row.group.inner ? row.group.node : row.node).after(row.tail);
        this.follow(from);
        return;
      }
      case 'tool.end': {
        const row = this.calls.get(d.tool_call_id), from = this.at();
        if (row && !row.result) row.end(toolEnded(d));
        if (d.tool === 'exit_plan_mode') this.plan.read();
        this.follow(from);
        this.status('Working');
        return;
      }
      case 'user.message':
        this.read(d, e);
        return;
      case 'todo.updated':
        this.plan.news(d.todos);
        return;
      case 'model.retry':
        this.status(`The model did not answer, trying again (${Number(d.attempt) || 1} of ${Number(d.max_attempts) || 1})`);
        return;
      case 'model.waiting':
        this.status(d.over ? 'Working' : 'Waiting for the model');
        return;
      case 'context.compacting':
        this.status('Summarizing the conversation');
        return;
      case 'context.compacted':
        if (!old) this.news('The conversation so far was summarized.');
        return;
      case 'settings.switches_off':
        if (!old && d.message) this.news(String(d.message), 'warn');
        return;
      case 'question.asked':
      case 'question.answered':
      case 'approval.required':
        this.store.soon('asks', () => this.store.readAsks());
        return;
      case 'task.completed':
        // A model that does not stream has its answer only here.
        if (!old && !this.wrote && typeof d.output === 'string' && d.output.trim()) this.delta(d.output, -1);
        this.finish('OnlyBash has answered.');
        return true;
      case 'task.failed':
        this.finish('The turn failed.');
        this.news(String(d.error || 'The turn failed.'), 'failed');
        return true;
      case 'task.cancelled':
        this.finish('Stopped.');
        this.news('Stopped', 'stopped');
        return true;
    }
  }

  delta(text, turn) {
    if (!text) return;
    if (!this.answer || this.answer.turn !== turn) {
      this.endAnswer();
      this.closeGroup();
      const live = el('div'), node = el('div', { class: 'answer live' }, el('h2', { class: 'unseen' }, 'OnlyBash'), live);
      this.answer = { turn, node, live, text: '', done: 0 };
      this.append(node);
    }
    this.drew = this.wrote = true;
    this.answer.text += text;
    if (!this.frame) this.frame = requestAnimationFrame(() => { this.frame = 0; this.drawAnswer(); });
  }

  // drawAnswer builds only the paragraph that still grows.
  drawAnswer() {
    const a = this.answer;
    if (!a) return;
    const from = this.at(), rest = a.text.slice(a.done), whole = settled(rest);
    if (whole > 0) {
      a.live.before(markdown(rest.slice(0, whole)));
      a.done += whole;
    }
    a.live.className = 'answer';
    a.live.replaceChildren(markdown(a.text.slice(a.done)));
    this.follow(from);
  }

  endAnswer() {
    const a = this.answer;
    this.answer = null;
    if (!a) return;
    const from = this.at();
    if (a.text.trim()) {
      a.node.replaceChildren(a.node.firstChild, markdown(a.text));
      a.node.classList.remove('live');
    } else {
      a.node.remove();
    }
    this.follow(from);
  }

  async stop() {
    if (!this.running || this.stopButton.getAttribute('aria-disabled')) return;
    this.stopButton.setAttribute('aria-disabled', 'true');
    this.status('Stopping');
    try {
      await api.stop(this.running.task_id);
    } catch (err) {
      if (err.status === 409) return; // it is over: the stream says so
      this.stopButton.removeAttribute('aria-disabled');
      this.status('Working');
      this.say(err.message, true);
      this.news('It was not stopped. ' + err.message, 'failed');
    }
  }

  // --- what the person writes ---

  async send() {
    const text = this.field.value.trim();
    if (this.checking || this.pictures.reading || !text && !this.pictures.list.length) return;
    if (this.compacting) { this.complete.tell(words.compactFirst); return; }
    let command = null;
    if (commandIn(text)) {
      this.checking = true;
      try {
        command = await this.complete.command(text);
      } catch (err) {
        if (!this.gone) this.complete.tell(words.commandsNot(err.message));
        return;
      } finally {
        this.checking = false;
      }
      if (this.gone || this.field.value.trim() !== text) return;
      if (command && command.act !== 'send') {
        const not = run(this, command);
        if (not) { this.complete.tell(not); return; }
        this.complete.shut();
        this.complete.take(text);
        this.field.value = '';
        drafts.set(this.id, '');
        this.grow();
        return;
      }
    }
    if (text.length > 100000) {
      this.news('This message is too long: at most 100,000 characters can be sent.', 'failed');
      return;
    }
    this.field.value = '';
    drafts.set(this.id, '');
    this.grow();
    const id = api.newId(), pictures = this.pictures.take(), u = { text, pictures, files: this.complete.take(text), command: !!command, node: this.you(text), fate: el('div', { class: 'fate' }) };
    if (pictures.length) u.node.append(thumbs(pictures));
    u.node.append(u.fate);
    this.unread.set(id, u);
    if (this.now) this.talk.querySelector('.wait')?.remove();
    this.room().append(u.node);
    this.toEnd();
    this.deliver(id, u);
  }

  async deliver(id, u) {
    u.node.classList.remove('lost');
    if (!this.now) { // load sends it
      u.waits = u.early = true;
      u.fate.replaceChildren(el('span', {}, words.whenRead), this.takeBack(id, u));
      return;
    }
    u.waits = (u.pictures.length > 0 || u.command) && !!this.running && !u.tried;
    if (u.waits) {
      u.fate.replaceChildren(el('span', {}, words.afterTurn), this.takeBack(id, u));
      return;
    }
    u.fate.replaceChildren('Sending…');
    this.sending++;
    const effort = chosenEffort(this.id);
    try {
      const { task_id: task, queued } = await api.send(this.id, u.text, id, u.tried, await upload(u.pictures), effort, u.files);
      if (!queued) effortSent(this.id, effort);
      if (this.gone) return;
      if (queued) {
        if (this.unread.has(id)) {
          u.queued = true;
          u.fate.replaceChildren('It is read after the present step.');
          if (this.running?.task_id !== task) this.attach(await api.task(task), true);
        }
      } else {
        this.settle(id, u);
        this.attach({ task_id: task, session_id: this.id, created_at: new Date().toISOString() }, true);
      }
    } catch (err) {
      if (this.gone) { drafts.set(this.id, u.text); giveBack(this.id, u.pictures); return; }
      if (err.code === 'turn_runs') { // one that this page has not heard of yet
        u.waits = true;
        u.fate.replaceChildren(el('span', {}, words.afterTurn), this.takeBack(id, u));
        if (!this.running) setTimeout(() => this.sendWaiting(), 2000);
        return;
      }
      if (err.code === 'effort_fixed' || err.code === 'effort_denied') effortSent(this.id, effort);
      if (err.code === 'picture_gone') sendAnew(u.pictures);
      u.tried = true;
      u.node.classList.add('lost');
      // With the same id it is sent once, even when only the answer was lost.
      u.fate.replaceChildren(el('span', { class: 'wrong' }, 'Not sent. ' + err.message), button('Send again', () => this.deliver(id, u)), this.takeBack(id, u));
      this.say('The message was not sent. ' + err.message, true);
    } finally {
      this.sending--;
      const later = this.later;
      this.later = null;
      if (later && !this.sending) this.heardOf(later);
    }
  }

  // sendWaiting sends what waited for the end of a turn, one after the other.
  sendWaiting() {
    if (this.gone || this.running) return;
    const [id, u] = [...this.unread].find(([, x]) => x.waits) || [];
    if (u) this.deliver(id, u);
  }

  // sendEarly sends what was written before the conversation was read.
  async sendEarly() {
    for (const [id, u] of [...this.unread]) {
      if (!u.early || !this.now || this.gone || !this.unread.has(id)) continue;
      u.early = false;
      await this.deliver(id, u);
    }
  }

  takeBack(id, u) {
    return button('Edit', () => {
      this.unread.delete(id);
      u.node.remove();
      this.field.value = [u.text, this.field.value].filter(Boolean).join('\n');
      this.complete.back(u.text, u.files);
      this.pictures.put([...u.pictures, ...this.pictures.list].slice(0, 10));
      this.grow();
      this.field.focus();
    }, 'plain');
  }

  settle(id, u) {
    this.unread.delete(id);
    u.fate.remove();
  }

  notRead(id, u) {
    u.queued = false;
    u.node.classList.add('lost');
    const again = button('Send again', () => {
      this.unread.delete(id);
      const next = api.newId();
      this.unread.set(next, u);
      this.deliver(next, u);
    });
    u.fate.replaceChildren(el('span', {}, 'The turn ended before it read this.'), again, this.takeBack(id, u));
  }

  // read moves the messages that the turn has read to where it read them.
  read(d, e) {
    (d.ids || []).forEach((id, i) => {
      const u = this.unread.get(id), text = String(d.texts?.[i] ?? '');
      if (u) {
        this.settle(id, u);
        this.endAnswer();
        this.closeGroup();
        this.append(u.node);
      } else if (Date.parse(e.at) > this.known && text && !this.last?.some((l) => l.content === text && Math.abs(Date.parse(l.timestamp) - Date.parse(e.at)) < 5000)) {
        this.endAnswer();
        this.closeGroup();
        this.append(this.you(text));
      }
      if (d.blocked) this.news('A hook did not let this message through: ' + String(d.reason || ''), 'failed');
    });
  }

  // --- what waits for the person ---

  drawAsks() {
    let focus = false;
    const now = this.store.asksOf(this.id), ids = new Set(now.map((a) => a.approval_id));
    for (const [id, c] of this.cards) {
      if (ids.has(id)) continue;
      const had = c.card.contains(document.activeElement);
      c.close();
      c.card.remove();
      this.cards.delete(id);
      if (!c.over) this.news('Answered in another place: ' + c.title);
      if (had) focus = true;
    }
    // One at a time, the oldest first, as in the terminal.
    const next = now[0];
    if (next && !this.cards.size) {
      const c = question(next, {
        agent: oneLine(next.agent, 60),
        look: () => this.look(),
        done: (how) => {
          c.over = how !== 'elsewhere';
          if (how === 'declined') this.news('Declined: ' + c.title);
          this.store.asks.delete(next.approval_id);
          this.store.tell('asks');
        },
      });
      this.cards.set(next.approval_id, c);
      const from = this.at();
      this.asks.replaceChildren(c.card);
      // One that would take more than half of the page stands behind what was said, and
      // scrolls with it: all of it can be read, and so can what came before.
      const long = c.card.scrollHeight > this.main.clientHeight / 2;
      if (long) { this.within.replaceChildren(c.card); this.sizes.observe(c.card); }
      from && long ? this.toEnd() : this.follow(from);
      this.say(c.title + '. The question is below the conversation.', true);
    }
    this.drawLine();
    this.status();
    if (focus) ([...this.cards.values()][0]?.card || this.field).focus({ preventScroll: true });
    this.drawTop();
  }
}

// part holds entries, n of them.
function part(n) {
  const node = el('div', { class: 'part' });
  if (n) node.style.setProperty('--tall', 50 * n + 'px');
  return node;
}

// long shows a text, and of a very long one the beginning until more is asked.
function long(text) {
  const pre = el('pre', { tabindex: 0, role: 'group', 'aria-label': 'Text' });
  if (text.length <= most) {
    pre.append(text);
    return pre;
  }
  pre.append(text.slice(0, most));
  const all = button(`Show all of it (${count(text.length, 'character', 'characters')})`, () => {
    pre.textContent = text;
    all.remove();
    pre.focus();
  });
  return el('div', {}, pre, all);
}
