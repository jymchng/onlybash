// The conversations and what waits for the person, kept up to date by the
// server's notices. The parts of the page listen for 'list' and 'asks'.

import * as api from './api.js';
import { working } from './entries.js';

const page = 50;

export class Store extends EventTarget {
  constructor(problem) {
    super();
    this.problem = problem;
    this.rows = new Map(); // session id → {id, task, session}
    this.asks = new Map(); // approval id → the approval, with `root`, its conversation
    this.parents = new Map(); // task id → its task, for the agents that ask
    this.next = '';
    this.loaded = false;
    this.error = null;
    this.timers = new Map();
  }
  tell(what, detail) { this.dispatchEvent(new CustomEvent(what, { detail })); }

  start(lost) {
    this.load();
    this.end = api.changes({ state: lost, event: (e) => this.changed(e), failed: this.problem });
    // A notice can be missed; now and then all is read again.
    this.slow = setInterval(() => { if (document.visibilityState !== 'hidden') this.load(); }, 60000);
  }
  stop() {
    this.end?.();
    clearInterval(this.slow);
    for (const t of this.timers.values()) clearTimeout(t);
  }

  async load(more = false) {
    try {
      const [tasks, sessions] = await Promise.all([
        api.tasks({ roots: true, latest_per_session: true, order: 'desc', limit: page, after: more ? this.next : undefined }),
        more ? { sessions: [] } : api.sessions({ order: 'desc', limit: 200 }),
        more ? null : this.readAsks(),
      ]);
      if (more || !this.loaded) this.next = tasks.next_cursor || '';
      const known = new Map((sessions.sessions || []).map((s) => [s.session_id, s]));
      const missing = [];
      for (const task of tasks.tasks || []) {
        if (!task.session_id || task.aside) continue;
        const row = this.rows.get(task.session_id) || { id: task.session_id };
        row.task = task;
        row.session = known.get(row.id) || row.session;
        if (!row.session) missing.push(row);
        this.rows.set(row.id, row);
      }
      this.loaded = true;
      this.error = null;
      this.tell('list');
      for (let i = 0; i < missing.length; i += 4) { // a few at a time
        await Promise.all(missing.slice(i, i + 4).map(async (row) => { row.session = await api.session(row.id).catch(() => ({})); }));
        this.tell('list');
      }
    } catch (err) {
      this.error = err;
      this.tell('list');
    }
  }

  // readAsks reads what waits. Never two at once: the answer of the older one
  // could come last and hide a question that was asked meanwhile.
  readAsks() {
    if (this.reading) {
      this.unsure = true;
      return this.reading;
    }
    this.reading = (async () => {
      try {
        do {
          this.unsure = false;
          await this.readAsksOnce();
        } while (this.unsure);
      } finally {
        this.reading = null;
      }
    })();
    return this.reading;
  }

  async readAsksOnce() {
    const list = (await api.approvals()).approvals || [];
    const asks = new Map();
    for (const a of list) {
      const old = this.asks.get(a.approval_id);
      asks.set(a.approval_id, old || Object.assign(a, await this.rootOf(a)));
    }
    this.asks = asks;
    this.tell('asks');
  }

  // rootOf finds the conversation of an agent that asks.
  async rootOf(a) {
    let id = a.task_id, own = null, session = a.session_id;
    for (let i = 0; i < 6 && id; i++) {
      let task = this.parents.get(id);
      if (!task) {
        task = await api.task(id).catch(() => null);
        if (!task) break;
        this.parents.set(id, task);
      }
      own ||= task;
      session = task.session_id || session;
      id = task.parent_task_id;
    }
    return { root: session, agent: own?.parent_task_id ? own.input || 'agent' : '' };
  }

  asksOf(session) { return [...this.asks.values()].filter((a) => a.root === session).sort((a, b) => (a.requested_at < b.requested_at ? -1 : 1)); }

  // soon does a thing once for many notices that come together.
  soon(name, act) {
    if (this.timers.has(name)) return;
    this.timers.set(name, setTimeout(() => { this.timers.delete(name); act().catch(() => {}); }, 150));
  }

  changed(e) {
    if (e.type === 'web.reload') {
      this.soon('all', () => this.load());
      this.tell('again');
      return;
    }
    if (e.type === 'task.changed') {
      if (e.state === 'WAITING_FOR_APPROVAL' || [...this.asks.values()].some((a) => a.task_id === e.task_id)) this.soon('asks', () => this.readAsks());
      this.soon('task ' + e.task_id, async () => {
        const task = await api.task(e.task_id);
        this.parents.delete(e.task_id);
        if (task.parent_task_id || !task.session_id || task.aside) return;
        const row = this.rows.get(task.session_id) || { id: task.session_id };
        if (!row.task || row.task.task_id === task.task_id || task.created_at >= row.task.created_at) row.task = task;
        if (!row.session) row.session = await api.session(row.id).catch(() => ({}));
        this.rows.set(row.id, row);
        this.tell('list');
        this.tell('task', task);
      });
    } else if (e.type === 'session.changed' && this.rows.has(e.session_id)) {
      this.soon('session ' + e.session_id, async () => {
        this.rows.get(e.session_id).session = await api.session(e.session_id);
        this.tell('list');
      });
    }
  }

  // groups are the rows as the list shows them.
  groups() {
    const waits = new Set([...this.asks.values()].map((a) => a.root));
    const rows = [...this.rows.values()]
      .sort((a, b) => (when(a) < when(b) ? 1 : -1));
    const waiting = rows.filter((r) => waits.has(r.id) || r.task.state === 'WAITING_FOR_APPROVAL');
    const busy = rows.filter((r) => !waiting.includes(r) && working(r.task.state));
    const quiet = rows.filter((r) => !waiting.includes(r) && !busy.includes(r)), listed = quiet.filter((r) => !r.session?.archived);
    return { waiting, busy, pinned: listed.filter((r) => r.session?.pinned), rest: listed.filter((r) => !r.session?.pinned), archived: quiet.filter((r) => r.session?.archived) };
  }
}

export const when = (row) => row.task.finished_at || row.task.started_at || row.task.created_at;
