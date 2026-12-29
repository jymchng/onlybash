// What a conversation is about to do: its plan and its task list. On a phone
// they are folded above the message line, on a wide screen they stand beside
// the answer.

import * as api from './api.js';
import { button, el } from './dom.js';
import { markdown } from './markdown.js';
import { printable } from './text.js';
import { words } from './words.js';

export class Plan {
  constructor(id) {
    this.id = id;
    this.wide = matchMedia('(min-width: 1200px)');
    this.sum = el('summary');
    this.list = el('ul');
    this.todos = el('details', { class: 'todos', hidden: true }, this.sum, this.list);
    this.what = el('summary');
    this.text = el('div', { class: 'answer' });
    this.plan = el('details', { class: 'planned', hidden: true }, this.what, this.text);
    this.wrong = el('p', { class: 'wrong', role: 'alert', hidden: true });
    this.node = el('aside', { class: 'beside', 'aria-label': words.beside, hidden: true }, this.wrong, this.todos, this.plan);
    this.fold = () => { this.todos.open = this.plan.open = this.wide.matches; };
    this.wide.addEventListener('change', this.fold);
    this.fold();
  }
  close() {
    this.gone = true;
    this.wide.removeEventListener('change', this.fold);
  }

  // read gets what was written before the page looked.
  async read() {
    const mine = this.reading = {}, heard = this.heard;
    let got;
    try {
      got = await api.plan(this.id);
    } catch (err) {
      if (this.gone || this.reading !== mine || err.offline) return; // the page says so, and reads again
      this.wrong.hidden = false;
      this.wrong.replaceChildren(words.planNotRead + ' ' + err.message + ' ', button(words.tryAgain, () => this.read()));
      this.show();
      return;
    }
    if (this.gone || this.reading !== mine) return;
    this.wrong.hidden = true;
    if (heard === this.heard) this.draw(got.todos); // else the stream was newer
    this.say(got.plan || '', got.answer || '');
  }

  news(todos) {
    this.heard = {};
    this.live = true;
    this.draw(todos);
  }

  // turn is told when one begins or ends: a list of which all is done goes
  // with its turn.
  turn() {
    this.live = false;
    this.draw(this.last);
  }

  draw(todos) {
    this.last = todos;
    const list = Array.isArray(todos) ? todos : [], done = list.filter((t) => t.status === 'completed').length;
    const mark = { completed: ['☑', 'done'], in_progress: ['▸', 'now'] };
    this.todos.hidden = !list.length || done === list.length && !this.live;
    this.sum.textContent = words.tasks(done, list.length);
    this.list.replaceChildren(...list.map((t) => {
      const [sign, word] = mark[t.status] || ['☐', 'open'];
      return el('li', { class: t.status === 'completed' ? 'completed' : '' }, el('span', { 'aria-hidden': 'true' }, sign + ' '), el('span', { class: 'unseen' }, word + ': '), printable(t.content), t.owner && el('span', { class: 'dim' }, ' · ' + printable(t.owner)));
    }));
    this.show();
  }

  say(plan, answer) {
    this.plan.hidden = !plan;
    this.what.textContent = words.plan(answer);
    if (this.was !== plan) this.text.replaceChildren(markdown(plan));
    this.was = plan;
    this.show();
  }

  show() { this.node.hidden = this.todos.hidden && this.plan.hidden && this.wrong.hidden; }
}
