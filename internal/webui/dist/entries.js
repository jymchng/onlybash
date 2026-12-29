// What the transcript's entries and the events of a turn say, as plain values
// for talk.js to draw.

import { oneLine, plainOutput } from './text.js';

const names = {
  bash: 'Bash', web_fetch: 'Fetch', web_search: 'Web search', skill: 'Skill', task: 'Agent', agent: 'Agent', view_image: 'View image',
  ask_user_question: 'Question', exit_plan_mode: 'Plan', shell_output: 'Shell output', kill_shell: 'Stop shell',
};

export function toolName(tool) {
  if (names[tool]) return names[tool];
  const words = oneLine(tool || 'Tool', 80).replace(/^mcp__/, '').replace(/__/g, ' · ').replace(/_/g, ' ');
  return words.charAt(0).toUpperCase() + words.slice(1);
}

const object = (text) => {
  if (text && typeof text === 'object') return text;
  try {
    const value = JSON.parse(text);
    return value && typeof value === 'object' ? value : null;
  } catch {
    return null;
  }
};
const words = (value) => (typeof value === 'string' ? value : '');
const lines = (value) => (Array.isArray(value) ? value.filter((l) => typeof l === 'string').join('\n') : words(value));

// toolAbout is a call in one line, and whole.
export function toolAbout(tool, args, command) {
  const a = object(args) || {};
  const named = ['command', 'file_path', 'path', 'url', 'query', 'pattern', 'description', 'name', 'input'].map((k) => a[k]).find((v) => typeof v === 'string' && v);
  const about = words(command) || named || Object.values(a).find((v) => typeof v === 'string') || '';
  const keys = Object.keys(a);
  const whole = tool === 'bash' && typeof a.command === 'string' && keys.every((k) => k === 'command' || k === 'description')
    ? a.command : keys.length ? JSON.stringify(a, null, 2) : words(args) || words(command);
  return { about: oneLine(about, 200), whole: plainOutput(whole) };
}

// toolResult is what a stored result says: {summary, output, failed}.
export function toolResult(content) {
  const r = object(content);
  if (!r) return { summary: oneLine(content, 160), output: plainOutput(content), failed: false };
  const said = [words(r.stdout), words(r.stderr)].filter(Boolean).map((s) => s.replace(/\n$/, '')).join('\n');
  const error = words(r.error), code = typeof r.exit_code === 'number' ? r.exit_code : 0;
  if (error) return { summary: 'Error: ' + oneLine(error, 160), output: plainOutput([error, said].filter(Boolean).join('\n\n')), failed: true };
  if (code !== 0) return { summary: 'Error: Exit code ' + code, output: plainOutput(said), failed: true };
  if (said || 'stdout' in r) return { summary: oneLine(said.split('\n', 1)[0], 160) || 'No output', output: plainOutput(said), failed: false };
  return { summary: '', output: plainOutput(words(r.content) || JSON.stringify(r, null, 2)), failed: false };
}

// toolEnded is the same from a tool.end event, which has a part of the output.
export function toolEnded(d) {
  const more = Number(d.more) || 0;
  const said = [words(d.summary), lines(d.output), lines(d.stderr), lines(d.preview)].filter(Boolean).join('\n');
  return {
    summary: oneLine(d.summary, 160), failed: d.is_error === true,
    output: plainOutput(words(d.refused) || said) + (more > 0 ? `\n… ${more} more lines` : ''),
  };
}

// fromEntries turns entries into what is drawn, oldest first.
export function fromEntries(entries) {
  const out = [];
  for (const e of entries) {
    if (words(e.notice)) out.push({ kind: 'news', text: e.notice });
    if (e.role === 'user') {
      for (const n of e.notices || []) out.push({ kind: 'news', text: words(n.text), state: words(n.state), detail: words(n.detail) });
      if (words(e.content).trim()) out.push({ kind: 'you', text: e.content, files: e.files || [], task: e.task_id, at: e.timestamp });
    } else if (e.role === 'assistant') {
      if (words(e.content).trim()) out.push({ kind: 'answer', text: e.content });
      for (const c of e.tool_calls || []) {
        if (c.name !== 'todo_write') out.push({ kind: 'call', id: c.id, tool: c.name, args: c.arguments });
      }
    } else if (e.role === 'tool' && e.name !== 'todo_write') {
      out.push({ kind: 'result', id: e.tool_call_id, tool: e.name, ...toolResult(e.content) });
    }
    if (e.stopped) out.push({ kind: 'news', text: 'Stopped', state: 'stopped' });
  }
  return out;
}

export const working = (state) => ['CREATED', 'ACCEPTED', 'RUNNING', 'WAITING_FOR_APPROVAL', 'WAITING_FOR_AGENT', 'RECOVERING'].includes(state);

export function stateWords(state, waits) {
  if (waits || state === 'WAITING_FOR_APPROVAL') return ['Waits for you', 's-waits'];
  if (working(state)) return ['Working', 's-works'];
  if (state === 'FAILED') return ['Failed', 's-failed'];
  return [state === 'CANCELLED' ? 'Stopped' : 'Done', ''];
}
