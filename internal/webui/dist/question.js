// A question of a turn, with the terminal's words and choices. What is asked
// always stands above the choices, whole: they are reached by going past it.

import * as api from './api.js';
import { button, el, webLink } from './dom.js';
import { markdown } from './markdown.js';
import { count, printable, took } from './text.js';

const planHead = "Here is OnlyBash's plan:\n\n", planTail = '\n\nWould you like to proceed?';
const settle = 600; // ms: a tap meant for what stood here before does not count

// words is a label without the terminal's keys behind it.
const words = (label) => printable(label).replace(/ \((?:esc|shift\+tab)\)$/, '');

// question makes the card of an approval. done(how) is called when it is
// over: 'answered', 'declined' or 'elsewhere'. Whoever moves its choices calls
// moved of what comes back; look is called first at a tap, to find that out.
export function question(approval, { agent = '', done, look = () => {} }) {
  const asked = approval.questions || [], first = asked[0];
  const id = 'ask-' + approval.approval_id;
  const wrong = el('p', { class: 'wrong', role: 'alert' });
  const card = el('section', { class: 'ask', 'aria-labelledby': id, tabindex: -1 });
  let busy = false, held = false, clock = 0, since = Date.now();

  const moved = () => { since = Date.now(); };
  const early = () => { look(); return Date.now() - since < settle; };
  const send = async (request, how) => {
    if (busy || early()) return;
    busy = true;
    wrong.textContent = '';
    for (const b of card.querySelectorAll('button')) b.setAttribute('aria-disabled', 'true');
    try {
      await request();
      over(how);
    } catch (err) {
      busy = false;
      if (err.status === 409 && err.code !== 'confirm_required') return over('elsewhere');
      for (const b of card.querySelectorAll('button')) b.removeAttribute('aria-disabled');
      wrong.textContent = err.message + (err.offline ? ' Nothing was answered yet.' : '');
    }
  };
  const over = (how) => { clearInterval(clock); done(how); };
  const decline = () => send(() => api.decline(approval.approval_id), 'declined');

  const parts = [];
  const from = agent ? `The agent ${printable(agent)} asks` : '';
  if (!first) {
    // An approval of the API's queue: a browser may only refuse it.
    parts.push(el('h2', { id }, 'Approval needed'), el('p', { class: 'full' }, printable(approval.action + '\n' + approval.detail)),
      el('p', { class: 'dim' }, 'It can be approved where the task was started. Here you can only refuse it.'),
      wrong, el('div', { class: 'choices' }, button('Refuse', decline)));
  } else if (asked.length === 1 && (first.kind === 'permission' || first.kind === 'plan')) {
    parts.push(...single(first));
  } else {
    parts.push(form());
  }
  card.append(...parts);

  const limit = first?.timeout_seconds;
  if (limit) {
    const ends = Date.parse(approval.requested_at) + limit * 1000;
    const left = el('p', { class: 'dim' });
    const tick = () => {
      const ms = ends - Date.now();
      left.textContent = held ? 'It waits for you now.' : ms > 0 ? `It is refused by itself in ${took(ms)}.` : 'The time for it is over.';
    };
    // Somebody who reads or types here is there: the time stops.
    const stay = () => {
      if (held || early()) return;
      held = true;
      api.hold(approval.approval_id).then(tick, () => { held = false; });
    };
    for (const event of ['pointerdown', 'keydown', 'input']) card.addEventListener(event, stay);
    clock = setInterval(tick, 1000);
    tick();
    card.querySelector('h2').after(left);
  }
  return { card, title: card.querySelector('h2').textContent, moved, close: () => clearInterval(clock) };

  // single is a question with one tap for an answer.
  function single(q) {
    const plan = q.kind === 'plan';
    let text = String(q.question);
    const body = plan
      ? el('div', { class: 'plan answer' }, markdown(text.startsWith(planHead) ? text.slice(planHead.length).replace(planTail, '') : text))
      : el('p', { class: 'full' }, printable(text));
    const says = plan || q.options.some((o) => o.comment);
    const field = says && el('textarea', { class: 'field', rows: 1, id: id + '-more', dir: 'auto' });
    const choices = el('div', { class: 'choices' });
    const reply = (option, confirmed) => send(() => {
      const comment = says ? field.value.trim() : '';
      return api.answer(approval.approval_id, {
        answers: { [q.question]: option.label },
        ...(comment && option.comment ? { comment } : {}), ...(confirmed ? { confirmed: true } : {}),
      });
    }, 'answered');
    const list = () => choices.replaceChildren(...[
      ...q.options.map((o, i) => button([words(o.label), o.description && el('small', {}, printable(o.description))], () => (o.confirm ? twice(o) : reply(o)), i === 0 ? 'main-one' : '')),
      plan && button('Say what to change', () => {
        const said = field.value.trim();
        if (!said) { wrong.textContent = 'Write what to change first.'; field.focus(); return; }
        send(() => api.answer(approval.approval_id, { answers: { [q.question]: said } }), 'answered');
      }),
      q.options.length === 0 && button('Refuse', decline),
    ].filter(Boolean));
    const twice = (option) => {
      if (early()) return;
      const back = button('Back', () => { list(); moved(); choices.querySelector('button').focus(); });
      choices.replaceChildren(el('p', { class: 'words', role: 'alert' }, printable(option.confirm)), back, button(words(option.label), () => reply(option, true), 'main-one'));
      moved();
      back.focus();
    };
    list();
    return [
      el('h2', { id }, [from || (plan ? 'The plan is ready' : 'OnlyBash asks'), q.header && !plan ? ': ' + printable(q.header) : '']),
      body, elsewhere(q),
      says && el('label', { for: id + '-more', class: 'dim' }, plan ? 'What to change' : 'A comment with your answer, if you like'), field,
      wrong, choices,
    ].filter(Boolean);
  }

  // form is one or more questions that are answered together.
  function form() {
    const server = first.kind === 'mcp_server', groups = asked.map((q, i) => group(q, i));
    const post = (answers, confirmed) => send(() => api.answer(approval.approval_id, { answers, ...(confirmed ? { confirmed: true } : {}) }), 'answered');
    const last = el('div', { class: 'choices' });
    const ends = () => last.replaceChildren(
      el('button', { type: 'submit', class: 'button main-one' }, asked.length > 1 ? 'Send the answers' : 'Send the answer'),
      button('Decline to answer', decline, 'plain'));
    const twice = (words, answers) => {
      const back = button('Back', () => { ends(); moved(); last.querySelector('button').focus(); });
      last.replaceChildren(el('p', { class: 'words', role: 'alert' }, printable(words)), back, button('Send', () => post(answers, true), 'main-one'));
      moved();
      back.focus();
    };
    const submit = (e) => {
      e.preventDefault();
      if (early()) return;
      wrong.textContent = '';
      const answers = {};
      for (const [i, q] of asked.entries()) {
        const said = groups[i].answer();
        if (!said) {
          wrong.textContent = asked.length > 1 ? `Question ${i + 1} has no answer yet.` : 'Choose an answer first.';
          groups[i].node.querySelector('input, textarea')?.focus();
          return;
        }
        answers[q.question] = said;
      }
      const words = groups.map((g) => g.confirm()).find(Boolean);
      words ? twice(words, answers) : post(answers);
    };
    ends();
    // Another answer is asked about anew.
    return el('form', { class: 'choices', on: { submit, input: ends } },
      el('h2', { id }, from || (server ? `The MCP server ${printable(first.from)} asks` : asked.length > 1 ? `OnlyBash has ${count(asked.length, 'question', 'questions')}` : 'OnlyBash asks')),
      server && el('p', { class: 'dim' }, 'Answers go to this server. Do not enter passwords.'),
      groups.map((g) => g.node), wrong, last);
  }

  function group(q, i) {
    const type = q.multiSelect ? 'checkbox' : 'radio', name = id + '-' + i;
    const own = !q.closed && el('textarea', { class: 'field', rows: 1, dir: 'auto', 'aria-label': 'Your own answer', placeholder: 'Your own answer' });
    const picks = (q.options || []).map((o) => {
      const input = el('input', { type, name, checked: q.multiSelect && o.selected });
      return { input, label: o.label, confirm: o.confirm, node: el('label', { class: 'pick' }, input, el('span', {}, words(o.label), o.description && el('small', {}, printable(o.description)))) };
    });
    // One's own words are the answer to a question with one answer.
    if (own && !q.multiSelect) {
      own.addEventListener('input', () => { if (own.value.trim()) for (const p of picks) p.input.checked = false; });
      for (const p of picks) p.input.addEventListener('change', () => { own.value = ''; });
    }
    const url = q.url && webLink(q.url);
    return {
      node: el('fieldset', {}, el('legend', {}, printable(q.question)),
        q.url && el('p', { class: 'full' }, printable(q.url)), url && (url.append('Open this address'), el('p', {}, url)),
        elsewhere(q), el('div', { class: 'choices' }, picks.map((p) => p.node), own)),
      confirm: () => picks.find((p) => p.input.checked && p.confirm)?.confirm,
      answer: () => [...picks.filter((p) => p.input.checked).map((p) => p.label), own ? own.value.trim() : ''].filter(Boolean).join(', '),
    };
  }

  function elsewhere(q) {
    return q.in_terminal && el('p', { class: 'dim' }, 'There are more choices in the terminal.');
  }
}
