// Markdown as elements. The text is an agent's, and can be hostile: it is
// only ever put in as text, links lead to the web and say where, pictures are
// links, and every search in it has a limit, so none can make the page hang.

import { el, webLink, webAddress } from './dom.js';
import { printable } from './text.js';

const item = /^( *)([-*+]|\d{1,9}[.)])(?: +(.*)|)$/;
const fence = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)[^`]*$/;
const heading = /^ {0,3}(#{1,6}) +(.*)$/;
const rule = /^ {0,3}([-*_])(?: *\1){2,} *$/;
const divider = /^ *\|? *:?-+:? *(\| *:?-+:? *)*\|? *$/;

export function markdown(text) {
  const out = document.createDocumentFragment();
  blocks(String(text).replace(/\r\n?/g, '\n').replace(/\t/g, '    ').split('\n'), out, 0);
  return out;
}

// settled is how much of a text that still grows is whole paragraphs, which
// nothing that follows can change.
export function settled(text) {
  let at = 0, end = 0, open = '';
  for (const line of text.split('\n').slice(0, -1)) {
    at += line.length + 1;
    const f = fence.exec(line);
    if (open) {
      if (f && f[1].startsWith(open) && !f[2]) open = '';
    } else if (f) {
      open = f[1];
    }
    // Behind a list a blank line can stand between two entries, so the next
    // line has to be there first.
    const next = text.slice(at, at + 12);
    if (!open && line.trim() === '' && (next.length === 12 || next.includes('\n')) && !/^ |^[-*+] |^\d+[.)] /.test(next)) end = at;
  }
  return end;
}

function blocks(lines, out, depth) {
  let words = [];
  const flush = () => {
    if (words.length) {
      const p = el('p', { dir: 'auto' });
      inline(p, words.join('\n'), 0);
      out.append(p);
    }
    words = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    let m;
    if (line.trim() === '') {
      flush();
    } else if ((m = fence.exec(line))) {
      flush();
      const code = [], indent = line.length - line.trimStart().length;
      for (i++; i < lines.length; i++) {
        const close = fence.exec(lines[i]);
        if (close && close[1].startsWith(m[1]) && !close[2]) break;
        code.push(lines[i].slice(Math.min(indent, lines[i].length - lines[i].trimStart().length)));
      }
      out.append(el('pre', { tabindex: 0, role: 'group', 'aria-label': m[2] ? 'Code, ' + m[2].slice(0, 30) : 'Code' }, el('code', {}, printable(code.join('\n')))));
    } else if ((m = heading.exec(line))) {
      flush();
      const h = el('h' + Math.min(6, m[1].length + 2), { dir: 'auto' });
      inline(h, m[2].replace(/ #+ *$/, ''), 0);
      out.append(h);
    } else if (rule.test(line)) {
      flush();
      out.append(el('hr'));
    } else if (/^ {0,3}>/.test(line)) {
      flush();
      const inner = [];
      for (; i < lines.length && lines[i].trim() !== ''; i++) inner.push(lines[i].replace(/^ {0,3}> ?/, ''));
      i--;
      const quote = el('blockquote');
      depth < 6 ? blocks(inner, quote, depth + 1) : quote.append(printable(inner.join('\n')));
      out.append(quote);
    } else if (line.includes('|') && i + 1 < lines.length && lines[i + 1].includes('-') && lines[i + 1].length < 2000 && divider.test(lines[i + 1])) {
      flush();
      const rows = [cells(line)];
      for (i += 2; i < lines.length && lines[i].includes('|'); i++) rows.push(cells(lines[i]));
      i--;
      out.append(table(rows));
    } else if ((m = item.exec(line)) && (words.length === 0 || m[3])) {
      flush();
      i = list(lines, i, out, depth) - 1;
    } else {
      words.push(line.trimStart());
    }
  }
  flush();
}

// list draws the list that begins at line i, and returns the line behind it.
function list(lines, i, out, depth) {
  const first = item.exec(lines[i]), ordered = /\d/.test(first[2]), base = first[1].length;
  const node = el(ordered ? 'ol' : 'ul', ordered && parseInt(first[2], 10) !== 1 ? { start: parseInt(first[2], 10) } : {});
  while (i < lines.length) {
    const m = item.exec(lines[i]);
    if (!m || m[1].length < base || m[1].length > base + 3 || /\d/.test(m[2]) !== ordered || rule.test(lines[i])) break;
    const inner = [m[3] || ''], indent = m[1].length + m[2].length + 1;
    for (i++; i < lines.length; i++) {
      const line = lines[i], left = line.length - line.trimStart().length;
      if (line.trim() === '') {
        const next = lines[i + 1] || '';
        if (next.trim() === '' || next.length - next.trimStart().length < indent) break;
        inner.push('');
      } else if (left >= indent) {
        inner.push(line.slice(indent));
      } else if (item.test(line) || inner[inner.length - 1] === '' || fence.test(line) || heading.test(line)) {
        break;
      } else {
        inner.push(line.trimStart());
      }
    }
    const li = el('li', { dir: 'auto' }), box = /^\[([ xX])\] +/.exec(inner[0]);
    if (box) {
      li.className = 'todo';
      li.append(box[1] === ' ' ? '☐ ' : '☑ ');
      inner[0] = inner[0].slice(box[0].length);
    }
    if (depth >= 6) li.append(printable(inner.join('\n')));
    else if (inner.length === 1) inline(li, inner[0], 0);
    else {
      const body = document.createDocumentFragment();
      blocks(inner, body, depth + 1);
      const head = body.firstChild;
      if (head && head.nodeName === 'P') head.replaceWith(...head.childNodes); // a close list
      li.append(body);
    }
    node.append(li);
    while (i < lines.length && lines[i].trim() === '' && item.test(lines[i + 1] || '')) i++;
  }
  out.append(node);
  return i;
}

function cells(line) {
  return line.trim().replace(/^\||\|$/g, '').replace(/\\\|/g, '\u0001').split('|').slice(0, 50).map((c) => c.trim().replaceAll('\u0001', '|'));
}

function table(rows) {
  const line = (cellsOf, tag) => el('tr', {}, cellsOf.map((c) => {
    const cell = el(tag, tag === 'th' ? { scope: 'col', dir: 'auto' } : { dir: 'auto' });
    inline(cell, c, 0);
    return cell;
  }));
  return el('div', { class: 'wide', tabindex: 0, role: 'group', 'aria-label': 'Table' },
    el('table', {}, el('thead', {}, line(rows[0], 'th')), el('tbody', {}, rows.slice(1).map((r) => line(r, 'td')))));
}

const marks = { '**': 'strong', __: 'strong', '~~': 'del', '*': 'em', _: 'em' };

function inline(out, text, depth) {
  let plain = '';
  const none = new Set(); // what does not come again in this text
  const flush = () => { if (plain) out.append(printable(plain)); plain = ''; };
  const find = (what, from) => {
    if (none.has(what)) return -1;
    const at = text.indexOf(what, from);
    if (at < 0) none.add(what);
    return at;
  };
  for (let i = 0; i < text.length;) {
    const c = text[i];
    if (c === '\\' && /[!-/:-@[-`{-~]/.test(text[i + 1] || '')) {
      plain += text[i + 1];
      i += 2;
      continue;
    }
    if (c === '`') {
      let n = 1;
      while (text[i + n] === '`') n++;
      const run = '`'.repeat(n);
      let end = find(run, i + n);
      if (end >= 0 && text[end + n] !== '`') {
        flush();
        let code = text.slice(i + n, end).replace(/\n/g, ' ');
        if (/^ .*[^ ].* $/.test(code)) code = code.slice(1, -1);
        out.append(el('code', {}, printable(code)));
        i = end + n;
      } else {
        plain += run;
        i += n;
      }
      continue;
    }
    if (depth < 6 && (c === '[' || (c === '!' && text[i + 1] === '['))) {
      const from = i + (c === '!' ? 2 : 1), near = text.slice(from, from + 1500);
      const m = /^((?:[^[\]\\]|\\.|\[[^[\]]*\])*)\]\(\s*<?([^\s<>()]*(?:\([^\s<>()]*\)[^\s<>()]*)*)>?(?:\s+["'][^"']*["'])?\s*\)/.exec(near);
      const a = m && webLink(m[2]);
      if (a) {
        flush();
        if (c === '!') a.append('Picture: ' + printable(m[1] || m[2]));
        else inline(a, m[1], 6);
        out.append(a);
        // The words can say anything: the host is what counts.
        // They need no note when they are an address of that host themselves.
        const host = webAddress(m[2]).host, said = /\s/.test(m[1]) ? null : webAddress(m[1]) || webAddress('https://' + m[1]);
        if (!said || said.host !== host) out.append(el('span', { class: 'host' }, ' (' + printable(host) + ')'));
        i = from + m[0].length;
        continue;
      }
    }
    if (c === 'h' && depth < 6 && !/\w/.test(text[i - 1] || '')) {
      const m = /^https?:\/\/[^\s<>"'`]+/.exec(text.slice(i, i + 2100));
      if (m) {
        let address = m[0].replace(/[.,;:!?*_~\]]+$/, '');
        while (address.endsWith(')') && address.split(')').length > address.split('(').length) address = address.slice(0, -1);
        const a = webLink(address);
        if (a) {
          flush();
          a.append(printable(address));
          out.append(a);
          i += address.length;
          continue;
        }
      }
    }
    const two = text.slice(i, i + 2), mark = marks[two] ? two : marks[c] ? c : '';
    if (mark && depth < 6 && /\S/.test(text[i + mark.length] || '') && !(c === '_' && /\w/.test(text[i - 1] || ''))) {
      let end = find(mark, i + mark.length + 1);
      if (mark.length === 1) while (end > 0 && text[end + 1] === mark) end = find(mark, end + 2); // not a half of two
      if (end > 0 && /\S/.test(text[end - 1]) && !(c === '_' && /\w/.test(text[end + mark.length] || ''))) {
        flush();
        const node = el(marks[mark]);
        inline(node, text.slice(i + mark.length, end), depth + 1);
        out.append(node);
        i = end + mark.length;
        continue;
      }
    }
    if (c === '\n') {
      if (plain.endsWith('  ')) {
        plain = plain.trimEnd();
        flush();
        out.append(el('br'));
      } else {
        plain += '\n';
      }
      i++;
      continue;
    }
    plain += c;
    i++;
  }
  flush();
}
