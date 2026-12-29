// Pictures that go with a message. Each is drawn anew before it is sent: so
// it has the size that a model can use, the way it was held, and nothing of
// what a camera writes into a file, such as the place.

import * as api from './api.js';
import { button, el } from './dom.js';
import { words } from './words.js';

const most = 10;
const longest = 2576; // pixels, as internal/runtime/image_shrink.go

function draw(from, width, height, props) {
  const node = el('canvas', props);
  node.width = Math.max(1, Math.round(width));
  node.height = Math.max(1, Math.round(height));
  node.getContext('2d').drawImage(from, 0, 0, node.width, node.height);
  return node;
}

// open reads a file: {blob, small}, small being its picture for the page.
async function open(file) {
  let from;
  try {
    from = await createImageBitmap(file, { imageOrientation: 'from-image' });
  } catch {
    throw new Error(words.pictureNot);
  }
  try {
    const { width, height } = from, fit = Math.min(1, longest / Math.max(width, height)), box = 64 / Math.max(width, height);
    const whole = draw(from, width * fit, height * fit);
    const type = file.type === 'image/png' || file.type === 'image/gif' ? 'image/png' : 'image/jpeg';
    const blob = await new Promise((done) => whole.toBlob(done, type, 0.9));
    if (!blob) throw new Error(words.pictureNot);
    return { blob, small: draw(from, width * box, height * box, { 'aria-hidden': 'true' }) };
  } finally {
    from.close();
  }
}

const kept = new Map(); // conversation → pictures not sent, while the page is open

export class Pictures {
  constructor(id, { changed, problem }) {
    Object.assign(this, { id, changed, problem });
    this.list = kept.get(id) || [];
    this.input = el('input', { type: 'file', class: 'unseen', tabindex: -1, 'aria-hidden': 'true', on: { change: () => { this.add([...this.input.files]); this.input.value = ''; } } });
    this.input.multiple = true;
    this.input.accept = 'image/png,image/jpeg,image/gif,image/webp'; // an iPhone makes JPEG of its own kind for this
    this.button = button('+', () => this.input.click(), 'add', { 'aria-label': words.addPictures, title: words.addPictures });
    this.row = el('ul', { class: 'pictures', 'aria-label': words.pictures, hidden: true });
    this.draw();
  }

  // pasted takes the pictures of a paste, and says whether there were any.
  pasted(e) {
    const files = [...(e.clipboardData?.files || [])].filter((f) => f.type.startsWith('image/'));
    if (files.length) { e.preventDefault(); this.add(files); }
  }

  async add(files) {
    this.reading = (this.reading || 0) + 1;
    try {
      for (const f of files) {
        if (this.list.length >= most) { this.problem(words.picturesMost(most)); break; }
        try { this.put([...this.list, await open(f)]); } catch (err) { this.problem(err.message); }
      }
    } finally {
      this.reading--;
      this.changed();
    }
  }

  put(list) {
    this.list = list;
    list.length ? kept.set(this.id, list) : kept.delete(this.id);
    this.draw();
    this.changed();
  }

  take() { const all = this.list; this.put([]); return all; }

  draw() {
    this.row.hidden = !this.list.length;
    this.row.replaceChildren(...this.list.map((p, i) => el('li', {}, p.small, button('×', () => {
      this.put(this.list.filter((x) => x !== p));
      (this.row.querySelectorAll('button')[Math.min(i, this.list.length - 1)] || this.button).focus();
    }, 'plain', { 'aria-label': words.removePicture(i + 1) }))));
  }
}

// giveBack keeps pictures for a conversation whose page is left.
export function giveBack(id, list) {
  if (list?.length) kept.set(id, [...list, ...(kept.get(id) || [])].slice(0, most));
}

// upload sends what the computer has not got yet, and answers with the names.
export async function upload(list) {
  for (const p of list) p.name ||= (await api.addPicture(p.blob)).name;
  return list.map((p) => p.name);
}
export function sendAnew(list) { for (const p of list) p.name = ''; }

// thumbs are the pictures of a message, in the conversation.
export const thumbs = (list) => el('div', { class: 'pictures' }, list.map((p) => {
  const c = draw(p.small, p.small.width, p.small.height, { 'aria-hidden': 'true' });
  return c;
}), el('span', { class: 'unseen' }, words.withPictures(list.length)));
