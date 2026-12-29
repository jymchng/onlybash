// Words, numbers and characters.

// What is drawn as nothing or turns the direction of a line, as
// internal/termtext has it: it could hide a part of what a person decides on.
const hidden = /[\p{Cc}\p{Cf}\p{Variation_Selector}\p{Default_Ignorable_Code_Point}\u2028\u2029]/u;
const pictures = /[\p{Extended_Pictographic}\p{Emoji_Modifier}\ufe0f\u20e3]/u;

// printable writes such characters out, and keeps line ends and tabs. A
// joiner stays between letters and between pictures, which need it, and so
// does a selector behind a picture.
export function printable(text) {
  text = String(text ?? '');
  if (!hidden.test(text.replace(/[\n\t]/g, ''))) return text;
  const all = Array.from(text);
  let out = '';
  all.forEach((c, i) => {
    const before = all[i - 1] || '', after = all[i + 1] || '';
    const joins = (c === '\u200d' || c === '\u200c') && [before, after].every((x) => /[^\x00-\x7f]/u.test(x) && (/[\p{L}\p{M}]/u.test(x) || pictures.test(x)));
    const selects = (c === '\ufe0f' || c === '\ufe0e') && /[\p{Emoji}]/u.test(before);
    if (c === '\n' || c === '\t' || joins || selects || !hidden.test(c)) out += c;
    else out += '\\u' + (c.codePointAt(0) > 0xffff ? '{' + c.codePointAt(0).toString(16) + '}' : c.codePointAt(0).toString(16).padStart(4, '0'));
  });
  return out;
}

// plainOutput is a command's output without colours, and with what else a
// terminal would obey written out.
export function plainOutput(text) {
  return printable(String(text ?? '').replace(/\x1b\[[0-9;:]*m/g, '').replace(/\r\n/g, '\n'));
}

export function oneLine(text, most = 300) {
  const line = printable(String(text ?? '').slice(0, 4 * most).replace(/\s+/g, ' ').trim());
  return line.length > most ? line.slice(0, most) + '…' : line;
}

export function count(n, one, many) {
  return n.toLocaleString('en') + ' ' + (n === 1 ? one : many);
}

export function age(iso, now = Date.now()) {
  const s = Math.max(0, (now - Date.parse(iso)) / 1000);
  if (!(s >= 60)) return 'now';
  if (s < 3600) return Math.floor(s / 60) + ' min';
  if (s < 86400) return Math.floor(s / 3600) + ' h';
  if (s < 86400 * 30) return Math.floor(s / 86400) + ' d';
  return new Date(iso).toLocaleDateString('en', { day: 'numeric', month: 'short', year: 'numeric' });
}

export function took(ms) {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return s + 's';
  if (s < 3600) return Math.floor(s / 60) + 'm ' + (s % 60) + 's';
  return Math.floor(s / 3600) + 'h ' + Math.floor((s % 3600) / 60) + 'm';
}

export function folder(path) {
  return String(path || '').split(/[\\/]/).filter(Boolean).pop() || '';
}
