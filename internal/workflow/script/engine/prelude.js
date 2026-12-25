// What a script finds besides the language itself. It runs before the script,
// so nothing the script changes later reaches in here.
(function (host, global, maxItems) {
  'use strict'
  const { stringify, parse } = JSON
  const { isArray } = Array
  const PromiseAll = Promise.all.bind(Promise)

  function json(value, what) {
    try {
      return stringify(value)
    } catch (e) {
      throw new TypeError(what + ' cannot be written as JSON: ' + e.message)
    }
  }

  function agent(prompt, options) {
    if (typeof prompt !== 'string' || prompt === '') throw new TypeError('agent() needs a prompt')
    if (options !== undefined && options !== null && (typeof options !== 'object' || isArray(options))) {
      throw new TypeError('the options of agent() must be an object')
    }
    return host.agent(prompt, options ? json(options, 'the options of agent()') : '')
      .then(parse, message => { throw new Error(message) })
  }

  function list(name, value, what) {
    if (!isArray(value)) throw new TypeError(name + '() needs a list of ' + what)
    if (value.length > maxItems) {
      throw new RangeError(name + '() takes at most ' + maxItems + ' items, not ' + value.length)
    }
    return Array.from(value)
  }

  // In a group, what fails becomes null and the others go on.
  async function orNull(name, index, work) {
    try {
      return await work()
    } catch (e) {
      host.log(name + '(): item ' + (index + 1) + ' failed: ' + (e && e.message || e))
      return null
    }
  }

  async function parallel(tasks) {
    return PromiseAll(list('parallel', tasks, 'functions').map((task, i) =>
      orNull('parallel', i, () => (typeof task === 'function' ? task() : task))))
  }

  async function pipeline(items, ...steps) {
    if (steps.length === 0 || steps.some(s => typeof s !== 'function')) {
      throw new TypeError('pipeline() needs a list and a function')
    }
    return PromiseAll(list('pipeline', items, 'items').map((item, i) =>
      orNull('pipeline', i, async () => {
        let value = item
        for (const step of steps) value = await step(value, item, i)
        return value
      })))
  }

  function phase(title) { host.phase(String(title)) }
  function log(...parts) {
    host.log(parts.map(p => (typeof p === 'string' ? p : stringify(p) ?? String(p))).join(' '))
  }

  // A run that is started again must ask its agents the same things.
  const RealDate = Date
  function never(what) {
    throw new Error(what + ' is not available in a workflow, so that a run can be repeated; pass the value in args')
  }
  function WorkflowDate(...parts) {
    if (!new.target) never('Date()')
    if (parts.length === 0) never('new Date() without a time')
    return Reflect.construct(RealDate, parts, new.target)
  }
  WorkflowDate.prototype = RealDate.prototype
  Object.defineProperty(RealDate.prototype, 'constructor', { value: WorkflowDate, writable: true, configurable: true })
  WorkflowDate.UTC = RealDate.UTC
  WorkflowDate.parse = RealDate.parse
  WorkflowDate.now = () => never('Date.now()')
  Object.defineProperty(WorkflowDate, 'name', { value: 'Date' })
  global.Date = WorkflowDate
  Math.random = () => never('Math.random()')

  // No workflow needs raw memory, and goja's two critical holes were in it.
  for (const name of Object.getOwnPropertyNames(global)) {
    if (/Array$|^ArrayBuffer$|^SharedArrayBuffer$|^DataView$|^Atomics$/.test(name) && name !== 'Array') delete global[name]
  }

  Object.assign(global, { agent, parallel, pipeline, phase, log })
  return {
    result: value => json(value, 'the result') ?? 'null',
    args: text => { global.args = parse(text) },
  }
})
