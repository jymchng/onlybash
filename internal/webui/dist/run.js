// What a command after a / does in a conversation, where that is another thing
// than a message.

import { lookFirst } from './about.js';
import * as api from './api.js';
import { button, el } from './dom.js';
import { markdown } from './markdown.js';
import { startIn } from './new.js';
import { oneLine, printable } from './text.js';
import { words } from './words.js';

const places = { about: '/about', back: '/back', changes: '/changes' };
const parts = { '/context': '.room', '/usage': '.room', '/model': '#model', '/effort': '#effort', '/rename': '#name' };

// run does it, or gives a sentence that says why not. talk is the
// conversation's view (talk.js).
export function run(talk, { name, args, act }) {
  if (!act) return words.unknown(name);
  if (act === 'terminal') return words.onlyTerminal(name, talk.id);
  if (places[act]) { lookFirst(act === 'about' && parts[name]); location.hash = '#/c/' + encodeURIComponent(talk.id) + places[act]; return ''; }
  if (act === 'list') { location.hash = '#/'; return ''; }
  if (act === 'new') { startIn(talk.newest?.metadata?.project_dir); location.hash = '#/new'; return ''; }
  if (act === 'compact') return talk.running ? words.compactLater : (compact(talk, args), '');
  if (act === 'btw' && !args) return words.btwHow;
  aside(talk, act === 'recap' ? '' : args);
  return '';
}

async function compact(talk, args) {
  const row = talk.newsRow(words.compacting);
  row.setAttribute('role', 'status');
  talk.append(row);
  talk.compacting = true;
  try {
    const got = await api.compact(talk.id, args);
    if (talk.gone) return;
    await talk.load();
    if (!talk.gone) for (const text of [words.compacted(got.before, got.after), ...(got.messages || [])]) talk.news(text);
    talk.say(words.compacted(got.before, got.after));
  } catch (err) {
    if (talk.gone) return;
    row.replaceWith(talk.newsRow(err.offline ? words.compactLost : words.notCompacted(err.message), 'failed'));
    talk.say(words.notCompacted(err.message), true);
  } finally {
    talk.compacting = false;
  }
}

// aside asks beside the conversation. What comes back stands where it was
// asked until it is closed or the page is left; the conversation has none of it.
async function aside(talk, question) {
  const stop = new AbortController(), body = el('div', { class: 'answer', role: 'status' }, el('p', { class: 'dim' }, words.asking));
  const end = button(words.stopAsking, () => { stop.abort(); node.remove(); talk.asides.delete(node); talk.field.focus({ preventScroll: true }); });
  const node = el('section', { class: 'sidenote', 'aria-label': question ? words.aside : words.recap }, el('h2', {}, question ? words.aside : words.recap),
    question && el('p', { class: 'any asked', dir: 'auto' }, printable(question)), body, el('p', { class: 'dim' }, words.asideAbout), end);
  const earlier = question ? talk.askedAside.slice(-5) : [];
  talk.asides.set(node, stop);
  talk.append(node);
  talk.toEnd();
  try {
    const { answer } = await api.aside(talk.id, question ? { question, earlier } : { recap: true }, stop.signal);
    body.replaceChildren(markdown(answer));
    if (question) talk.askedAside.push({ question: question.slice(0, 5000), answer: answer.slice(0, 10000) });
  } catch (err) {
    if (stop.signal.aborted) return;
    body.replaceChildren(el('p', { class: 'wrong' }, words.notAsked(oneLine(err.message, 400))));
  }
  end.textContent = words.closeAside;
  if (!talk.gone) talk.follow(talk.atEnd());
}
