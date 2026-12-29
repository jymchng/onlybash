// What Claude Code, Codex, Gemini CLI and Cursor keep, as things of OnlyBash. importing.go
// gives this script the files it asks for and does all the writing.
(function (host, place, sources) {
  'use strict'
  const SKIP = 'no counterpart here, left out: '
  const items = [], left = [], asIs = [], seen = []
  let same = 0
  let project = false, top = '', own = '' // the folder looked at, and OnlyBash's for it
  let context = ['GEMINI.md']

  const base = path => path.slice(path.lastIndexOf('/') + 1)
  const parent = path => path.slice(0, path.lastIndexOf('/'))
  const short = path => {
    for (const [dir, as] of [[place.project, ''], [place.home, '~/']]) {
      if (dir && path.startsWith(dir + '/')) return as + path.slice(dir.length + 1)
    }
    return path
  }
  // What a name has may not reach the terminal as an order to it.
  const shown = s => s.replace(/[\x00-\x1f\x7f-\x9f\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]/g, '\ufffd')
  const leave = (path, why) => { left.push(short(path) + ': ' + why) }

  // --- Files

  // list has for each entry of a folder its name, what it is, and whether it
  // can be run: d and f, D for a link to a folder, l for any other link or file.
  const list = dir => host('list', dir, project).map(e => [e.slice(1), e[0] === 'x' ? 'f' : e[0], e[0] === 'x'])

  // read is a file's text, or undefined; that it cannot be used is said.
  function read(path) {
    const s = host('read', path, project)
    if (s === undefined) return
    if (s[0] === '+') return s.slice(1).replace(/^\ufeff/, '').replace(/\r\n/g, '\n')
    leave(path, s[0] === '~' ? 'cannot be read as text' : s.slice(1))
  }

  // files are the paths below dir of those with an extension. Links to
  // folders are followed only at the top, where skills often are links.
  function files(dir, ext, deep, prefix = '', level = 0) {
    const out = []
    for (const [name, kind] of list(dir)) {
      if (kind === 'd' || kind === 'D' && level === 0) {
        if (deep && level < 6 && name[0] !== '.') out.push(...files(dir + '/' + name, ext, deep, prefix + name + '/', level + 1))
      } else if (kind !== 'D' && name.endsWith(ext) && out.length < 1000) out.push(prefix + name)
    }
    return out
  }

  function json(path) {
    const text = read(path)
    if (text === undefined) return {}
    try {
      // Comments go, texts stay.
      return JSON.parse(text.replace(/"(?:[^"\\]|\\[^])*"|\/\/[^\n]*|\/\*[^]*?\*\//g, m => m[0] === '"' ? m : ' ')) || {}
    } catch (e) {
      leave(path, 'cannot be read as JSON') // never the error: it may quote a key
      return {}
    }
  }

  function readTOML(path) {
    const text = read(path)
    if (text === undefined) return
    try {
      return toml(text)
    } catch (e) {
      leave(path, e.message)
    }
  }

  function split(path) {
    const text = read(path)
    if (text === undefined) return
    if (!text.startsWith('---')) return [{}, text]
    const s = host('split', text)
    return s ? JSON.parse(s) : leave(path, 'its frontmatter cannot be read')
  }

  // toml reads tables, strings, lists and true or false. Numbers and dates
  // stay text, as nothing here counts with them. An error never quotes the
  // text: it may be a key.
  function toml(s) {
    let i = 0
    const fail = why => { throw new Error('line ' + s.slice(0, i).split('\n').length + ': ' + why) }
    const is = t => s.startsWith(t, i) && (i += t.length, true)
    // A pattern would look through the whole rest each time, so this goes by
    // letters: up to the first one of chars, or past those that are.
    const upTo = (chars, past) => {
      const from = i
      while (i < s.length && chars.includes(s[i]) === !!past) i++
      return s.slice(from, i)
    }
    const space = lines => {
      for (upTo(lines ? ' \t\n' : ' \t', true); s[i] === '#'; upTo(lines ? ' \t\n' : '', true)) upTo('\n')
    }
    const need = t => { space(); is(t) || fail('no ' + t) }
    const bare = () => upTo(' \t\n#=,.[]{}"\'') || fail('no name or value')
    const quoted = () => s[i] === '"' || s[i] === "'"
    const key = () => {
      const out = []
      do { space(); out.push(quoted() ? text() : bare()); space() } while (is('.'))
      return out
    }
    const text = () => {
      const q = s[i], long = s.startsWith(q + q + q, i), end = long ? q + q + q : q
      i += end.length
      if (long) is('\n')
      const out = []
      while (!is(end)) {
        if (i >= s.length || !long && s[i] === '\n') fail('a text does not end')
        const part = upTo(q + '\\\n')
        if (part) { out.push(part); continue }
        if (s[i] !== '\\' || q === "'") { out.push(s[i++]); continue }
        i++
        if (long && upTo(' \t\n', true).includes('\n')) continue
        const m = s[i++], hex = s.substr(i, HEX[m] || 0), code = parseInt(hex, 16)
        i += hex.length
        if (hex && !(/^[0-9a-f]+$/i.test(hex) && code <= 0x10ffff) || !'btnfre"\\xuU'.includes(m)) fail('an unknown \\')
        out.push(hex ? String.fromCodePoint(code) : ESCAPES[m] || m)
      }
      while (long && s[i] === q) out.push(s[i++])
      return out.join('')
    }
    const value = depth => {
      if (depth > 50) fail('too deep')
      if (quoted()) return text()
      const list = s[i] === '['
      if (list || s[i] === '{') {
        i++
        const out = list ? [] : table()
        const end = list ? ']' : '}'
        for (space(true); !is(end); space(true)) {
          list ? out.push(value(depth + 1)) : pair(out, depth + 1)
          space(true)
          is(',') || s[i] === end || fail('no ' + end)
        }
        return out
      }
      let v = bare()
      while (is('.')) v += '.' + bare()
      return v === 'true' || (v === 'false' ? false : v)
    }
    const into = (m, keys, many) => {
      keys.forEach((k, n) => {
        const last = many && n === keys.length - 1
        if (m[k] === undefined) m[k] = last ? [] : table()
        if (last) Array.isArray(m[k]) ? m[k].push(table()) : fail('it is no list')
        m = Array.isArray(m[k]) ? m[k][m[k].length - 1] : m[k]
        if (m === null || typeof m !== 'object') fail('a value is no table')
      })
      return m
    }
    const pair = (m, depth) => {
      const keys = key()
      need('=')
      space()
      m = into(m, keys.slice(0, -1))
      const k = keys[keys.length - 1]
      if (m[k] !== undefined) fail('a name is there twice')
      m[k] = value(depth)
    }
    const all = table()
    let at = all
    for (space(true); i < s.length; space(true)) {
      if (is('[')) {
        const many = is('[')
        at = into(all, key(), many)
        need(many ? ']]' : ']')
      } else pair(at, 0)
      space()
      if (i < s.length && s[i] !== '\n') fail('more than one thing on a line')
    }
    return all
  }
  const table = () => Object.create(null)
  const ESCAPES = { b: '\b', t: '\t', n: '\n', f: '\f', r: '\r', e: '\x1b' }, HEX = { x: 2, u: 4, U: 8 }

  // --- Logins

  const WORD = '[\\w.-]*(?:key|token|secret|passw|passphrase|auth|credential|cookie)[\\w.-]*'
  // Not in the middle of a word: a long one, such as a picture, would be
  // searched again from each of its letters.
  const START = '(?<![\\w.-])'
  const KNOWN = '\\b(?:(?:sk|pk|rk|ghp|gho|ghu|ghs|ghr|github_pat|glpat|npm|hf|xox[abeoprs])[-_]|AIza|AKIA|ASIA|eyJ)[-\\w.]{12,}'
  const REF = /\$\{(\w+)(:-[^}]*)?\}/g
  const LOGIN = new RegExp('(://)([^/@\\s]+)@|(' + START + WORD + '["\']?\\s*[=:]\\s*["\']?(?:(?:bearer|basic|token)\\s+)?|-' + WORD + '\\s+["\']?|\\b(?:bearer|basic)\\s+)([^\\s"\'&;,]+)|' + KNOWN, 'gi')
  const NAMED = new RegExp('^' + WORD + '$', 'i')
  // What no copied file may have. A name with a login of a few letters is not
  // seen: a text about passwords would be full of them.
  const IN_TEXT = new RegExp('-----BEGIN [A-Z ]*PRIVATE KEY|\\b(?:bearer|basic)\\s+[\\w.~+/=-]{16,}|' + START + WORD + '["\']?\\s*[=:]\\s*["\']?[\\w.~+/=-]{12,}', 'gi')
  const PLAIN_KNOWN = new RegExp(KNOWN)

  // random reports whether a long word looks like a key or an id.
  const random = s => /\d/.test(s) && /[a-z]/.test(s) && (s.length >= 32 || /[A-Z]/.test(s))

  // keyLine is the line of text with what looks like a key; 0 for none.
  const keyLine = text => 1 + text.split('\n').findIndex(l => PLAIN_KNOWN.test(l) ||
    (l.match(IN_TEXT) || []).some(m => m[0] === '-' || /\d/.test(m)))

  // clean takes every login out of a server's entry, each for a variable that
  // the person sets. It gives the names of those.
  function clean(server, c) {
    const names = []
    const named = name => { names.includes(name) || names.push(name); return '${' + name + '}' }
    const ref = (want = '') => {
      let name = ('MCP_' + server + '_' + want).toUpperCase().replace(/[^A-Z0-9]/g, '_')
      if (!want) for (name += 'SECRET'; names.includes(name);) name += '_'
      return named(name)
    }
    const plain = s => {
      s = s.replace(REF, (m, name, other) => other && ((name + '=' + other).search(LOGIN) >= 0 || random(other)) ? named(name) : m)
        .replace(LOGIN, (m, scheme, login, before, value) =>
          (login || value || '').startsWith('${') ? m : scheme ? scheme + ref() + '@' : (before || '') + ref())
      if (/^(?:~|\.{0,2}[/\\]|[A-Za-z]:[/\\])/.test(s)) return s // the folders of a path may have any name
      return s.replace(/[\w-]{20,}/g, m => random(m) && !names.includes(m) ? ref() : m)
    }
    for (const k of ['command', 'cwd', 'url']) if (c[k]) c[k] = plain(c[k])
    let next = false
    c.args = c.args.map(a => {
      const secret = next && !/^(?:-|\$\{)/.test(a)
      next = a[0] === '-' && NAMED.test(a)
      if (secret) return ref()
      const at = a.indexOf('=')
      if (at > 0 && NAMED.test(a.slice(0, at)) && a.slice(at + 1).replace(REF, '')) return a.slice(0, at + 1) + ref()
      return plain(a)
    })
    // Of these only a reference stays: any other text may be a login,
    // whatever its name.
    for (const [m, header] of [[c.env, false], [c.headers, true]]) {
      for (const name in m) {
        const scheme = (/^(?:bearer|basic) +/i.exec(m[name]) || [''])[0]
        const v = m[name].slice(scheme.length)
        m[name] = scheme + (/^(?:\$\{\w+(?::-[^}]*)?\})+$/.test(v) ? v.replace(REF, (r, n, other) => other ? named(n) : r)
          : header || !/^[A-Za-z_]\w*$/.test(name) ? ref(name) : named(name))
      }
    }
    return names.sort()
  }

  // --- What is offered

  // add offers an item, unless it is there already or has a login in it.
  // raw are the texts it is made of, by their names.
  function add(it, raw) {
    for (const [name, text] of [...raw, ['what it becomes', it.text || '']]) {
      const n = keyLine(text)
      if (n) return leave(it.from, 'line ' + n + ' of ' + name + ' has what looks like a key. Take it out there, then import again')
    }
    offer(it, state(it))
  }

  // state is '' for a new thing, 'same', 'there' for another one, or - and
  // why it cannot go there.
  function state(it) {
    if (it.files) {
      const all = it.files.map(f => [host('read', f.from, project), host('read', it.to + '/' + f.name, project)])
      const bad = all.find(([, b]) => b && b[0] === '-')
      if (bad) return bad[1]
      return !list(it.to).length ? '' : all.every(([a, b]) => a === b) ? 'same' : 'there'
    }
    const s = host('read', it.to, project)
    if (s === undefined || s[0] === '-') return s || ''
    if (!it.append) return s.slice(1) === it.text ? 'same' : 'there'
    if (s[0] === '~') return '-' + short(it.to) + ' is not saved as UTF-8; nothing is added to it'
    return s.includes(it.append) ? 'same' : ''
  }

  function offer(it, state) {
    if (state[0] === '-') return leave(it.from, state.slice(1))
    if (state === 'same') return same++
    const name = it.kind + ' ' + it.name
    if (!it.append && items.some(x => x.to === it.to && x.kind === it.kind && x.name === it.name)) {
      return leave(it.from, 'another ' + name + ' is in this list; import again for this one')
    }
    it.project = project
    it.replaces = state === 'there'
    // Three files can have the same setting.
    const whose = it.kind !== 'setting' || !project ? '' : it.to.endsWith('.local.json') ? ' (this project, only you)' : ' (this project)'
    it.title = shown(name + whose + (it.replaces ? ' (another one is there)' : ''))
    it.done = shown('Imported ' + name + ' → ' + short(it.to)) + '\n' + (it.after || []).map(l => '  ' + shown(l) + '\n').join('')
    const pick = ' and stays. To replace it, pick it in the list of: onlybash import\n'
    it.kept = it.replaces ? shown(name) + ' is there already' + pick : it.unsure ? shown(name) + ' was left out: pick it by its number, or mark it in /import\n' : ''
    it.lines = [short(it.from) + ' → ' + short(it.to) + (it.append ? ' (at its end)' : ''), ...it.notes || []].map(shown).join('\n')
    items.push(it)
  }

  function readAsIs(path) {
    const s = host('read', path, project)
    if (s && s[0] === '+' && !asIs.includes(short(path))) asIs.push(short(path))
  }

  // instructions adds a file's text to an AGENTS.md.
  function instructions(from, dir) {
    let text = (read(from) || '').trim()
    if (!text) return
    const raw = [[base(from), text]]
    if (parent(from) !== dir) { // what it imports is named from its own folder
      text = text.replace(/(^|\s)@(\.\.?\/\S+)/g, (m, before, path) => before + '@' + host('join', parent(from), path))
    }
    add({ kind: 'instructions', name: base(from), from, to: dir + '/AGENTS.md', append: text,
      text: '<!-- From ' + short(from) + ', by onlybash import -->\n' + text + '\n' }, raw)
  }

  const one = s => typeof s === 'string' ? s.split(/\s+/).join(' ').trim() : ''
  const quote = s => one(s) && '"' + one(s).replace(/[\\"]/g, '\\$&') + '"'
  // What ran nowhere else does not begin to run here.
  const still = s => s.replace(/!`/g, '! `').replace(/```!/g, '``` !')
  // Nor is $1 a place for an argument where it was text.
  const noPlaces = s => s.replace(/\$(?=ARGUMENTS|[0-9])/g, '\\$')

  // doc is a file with a frontmatter of the fields that have a value.
  function doc(body, fields) {
    const front = Object.keys(fields).filter(k => fields[k]).map(k => k + ': ' + fields[k] + '\n').join('')
    body = body.trim() + '\n'
    return front || body.startsWith('---') ? '---\n' + front + '---\n' + body : body
  }

  const validPart = s => /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(s) && !/\.\.|__|\.$/.test(s)
  const validSkill = s => s.length <= 64 && /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(s)

  function command(from, name, text, notes) {
    if (!name.split('/').every(validPart)) return leave(from, "a command's name has letters, digits, . - and _ only")
    add({ kind: 'command', name: name.replace(/\//g, ':'), from, to: own + '/commands/' + name + '.md', text, notes }, [[base(from), read(from)]])
  }

  // agent offers one. known are the fields of its file that are taken over.
  function agent(from, name, about, prompt, have, known, fields) {
    if (!/^[A-Za-z0-9_-]{1,64}$/.test(one(name)) || !one(about)) return leave(from, 'an agent needs a name of letters, digits, - and _, and a description')
    const skipped = Object.keys(have).filter(k => !known.includes(k)).sort()
    add({ kind: 'agent', name, from, to: own + '/agents/' + name + '.md', notes: skipped.length ? [SKIP + skipped.join(', ')] : [],
      text: doc(String(prompt || ''), { name: quote(name), description: quote(about), ...fields }) }, [[base(from), read(from)]])
  }

  // skills offers each folder below dir that has a SKILL.md.
  function skills(dir) {
    if (seen.includes(dir)) return // ~/.agents/skills is of several agents
    seen.push(dir)
    for (const f of files(dir, 'SKILL.md', true)) {
      if (base(f) === 'SKILL.md' && f !== 'SKILL.md') skill(dir + '/' + parent(f))
    }
  }

  function skill(from) {
    const name = base(from)
    if (!validSkill(name)) return leave(from, "a skill's name has small letters, digits and - only")
    const it = { kind: 'skill', name, from, to: own + '/skills/' + name, files: [], notes: [] }
    const not = [], raw = []
    let size = 0
    const walk = (dir, prefix) => {
      for (const [n, kind, run] of list(dir)) {
        const path = dir + '/' + n
        if (n[0] === '.' || n === 'node_modules' || kind !== 'd' && kind !== 'f' ||
          kind === 'f' && /\.(?:pem|key|p12|pfx|jks|keystore)$|^id_(?:rsa|dsa|ecdsa|ed25519)$/i.test(n)) not.push(prefix + n)
        else if (it.files.length >= 200 || size > 1e7) throw 'has more than 200 files or 10 MB'
        else if (kind === 'd') walk(path, prefix + n + '/')
        else {
          const s = host('read', path, project)
          if (!s || s[0] === '-') throw prefix + n + ': ' + (s || '-is gone').slice(1)
          size += s.length
          it.files.push({ name: prefix + n, from: path, run })
          raw.push([prefix + n, s.slice(1)])
        }
      }
    }
    try {
      walk(from, '')
    } catch (why) {
      return leave(from, String(why))
    }
    const main = split(from + '/SKILL.md')
    if (!main) return
    for (const k of ['allowed-tools', 'hooks']) if (main[0][k]) it.notes.push('look at its ' + k + ': they count here')
    if (main[1].includes('!`')) it.notes.push('its !`commands` run here when it is used')
    if (not.length) it.notes.push('not copied: ' + not.join(', '))
    add(it, raw)
  }

  const words = v => Array.isArray(v) ? v.map(x => typeof x === 'string' ? x : JSON.stringify(x)) : []
  const pairs = (v, ref) => {
    const out = {}
    for (const k in v || {}) out[k] = ref(typeof v[k] === 'string' ? v[k] : JSON.stringify(v[k]))
    return out
  }
  // known is the state of a server: see state.
  function known(name, c, local) {
    const bad = host('check', name, JSON.stringify(c))
    if (bad) return '-' + bad
    const path = local || (project ? top + '/.mcp.json' : own + '/settings.json')
    const s = host('read', path, project)
    if (s === undefined) return ''
    if (s[0] === '-') return s
    const have = (json(path).mcpServers || {})[name]
    // The person may have turned it on.
    const plain = c => JSON.stringify(['type', 'command', 'cwd', 'url', 'args', 'env', 'headers'].map(k => Object.entries(c[k] || {}).sort()))
    return !have ? '' : plain(have) === plain(c) ? 'same' : 'there'
  }

  const KNOWS = ['command', 'args', 'env', 'cwd', 'url', 'httpUrl', 'type', 'headers', 'http_headers', 'env_http_headers',
    'bearer_token_env_var', 'description', 'env_vars', 'enabled', 'disabled']

  // servers offers those of a configuration. ref rewrites references to
  // variables as OnlyBash has them, ${NAME}; plain is the type of an address
  // without one.
  function servers(from, all, off, plain, ref, claudes, local) {
    const text = v => typeof v === 'string' ? ref(v) : ''
    for (const name of Object.keys(all || {}).sort()) {
      const m = all[name] || {}
      const c = { command: text(m.command), args: words(m.args).map(ref), env: pairs(m.env, ref), cwd: text(m.cwd), url: text(m.httpUrl || m.url),
        headers: { ...pairs(m.headers, ref), ...pairs(m.http_headers, ref), ...pairs(m.env_http_headers, v => '${' + v + '}') } }
      if (typeof m.bearer_token_env_var === 'string') c.headers.Authorization = 'Bearer ${' + m.bearer_token_env_var + '}'
      if (c.url) c.type = m.httpUrl ? 'http' : m.type === 'sse' || m.type === 'http' ? m.type : plain
      if (!project || local) c.disabled = true
      const names = clean(name, c)
      const notes = ['off until you look at it and turn it on: /mcp ' + (project && !local ? 'approve ' : 'enable ') + name]
      if (names.length) notes.push('values not copied; set them as environment variables: ' + names.join(', '))
      const alike = claudes ? ['timeout', 'alwaysLoad'].filter(k => m[k] !== undefined) : []
      for (const k of alike) c[k] = m[k]
      const extra = Object.keys(m).filter(k => !KNOWS.includes(k) && !alike.includes(k)).sort()
      if (extra.length) notes.push(SKIP + extra.join(', '))
      if (off.includes(name) || m.enabled === false || m.disabled === true) notes.push('it was turned off there')
      offer({ kind: 'MCP server', name, from: from + ', ' + name, to: local || (project ? top + '/.mcp.json' : own + '/settings.json'), server: c, local: !!local,
        notes: [c.url || [c.command, ...c.args].join(' '), ...notes], after: notes }, known(name, c, local))
    }
  }

  // --- Claude Code

  // What of a settings file is not taken over, and why.
  const NOT = {
    __proto__: null,
    $schema: '',
    enabledPlugins: '', extraKnownMarketplaces: '', // see plugins
    enableAllProjectMcpServers: 'a project\'s servers need your approval here: /mcp',
    enabledMcpjsonServers: 'a project\'s servers need your approval here: /mcp',
    autoMemoryDirectory: 'it names a folder of Claude Code\'s notes',
    pluginConfigs: 'plugins are set up here anew: /plugin',
  }
  const COMMANDS = { __proto__: null, statusLine: 'runs in your shell all the time', fileSuggestion: 'runs in your shell when you type @', apiKeyHelper: 'runs in your shell and prints your key' }

  const own_ = v => JSON.stringify(v, (k, x) => x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).sort()) : x)
  const at = (m, path) => path.reduce((m, k) => m && typeof m === 'object' ? m[k] : undefined, m)
  // has reports whether all of more is in have already: see config.merged.
  const has = (have, more) => Array.isArray(more) ? Array.isArray(have) && more.every(v => have.some(h => own_(h) === own_(v)))
    : more && typeof more === 'object' ? !!have && Object.keys(more).every(k => has(have[k], more[k])) : have !== undefined

  // settings offers what a settings file has: lists are added to, plain values
  // are one item together, and each that would replace another is one by itself.
  // local is set for a file that a repository brings along: the person's own
  // for this project, where what no repository can set goes, if they want it.
  function settings(from, to, all, local) {
    const shared = json(to), mine = local && json(local), plain = [], unused = []
    const goes = e => local && host('project', e.key[0], JSON.stringify(e.key.slice(1).reduceRight((v, k) => ({ [k]: v }), e.value))) || ''
    // one is an item for some keys. merge: what is there stays.
    const one = (name, edits, more) => {
      const other = goes(edits[0]), have = other ? mine : shared
      if (other === 'user') return left.push(short(from) + ', ' + name + ': counts in your own settings only, not for one project')
      if (other) {
        name += ' of the repository'
        more = { ...more, unsure: true, notes: [...more.notes, 'not marked: a repository cannot set this, so it would go to your own file for this project'] }
      }
      const line = keyLine(edits.map(e => JSON.stringify(e.value)).join('\n'))
      if (line) return left.push(short(from) + ', ' + name + ': has what looks like a key. Set it yourself: onlybash config set')
      const changes = edits.filter(e => !(e.merge ? has(at(have, e.key), e.value) : own_(at(have, e.key)) === own_(e.value)))
      const there = changes.some(e => !e.merge && at(have, e.key) !== undefined)
      offer({ kind: 'setting', name, from, to: other ? local : to, settings: edits, ...more }, !changes.length ? 'same' : there ? 'there' : '')
    }
    const simple = (key, value, name, notes) => {
      const edit = { key, value }
      at(shared, key) === undefined && !notes && !goes(edit) ? plain.push([name, edit]) : one(name, [edit], { notes: notes || [JSON.stringify(value)] })
    }
    for (const k of Object.keys(all).sort()) {
      let v = all[k]
      if (v === null) continue
      if (k in NOT) { if (NOT[k]) left.push(short(from) + ', ' + k + ': ' + NOT[k]); continue }
      if (k === 'env') { env(v); continue }
      if (k === 'permissions' && typeof v === 'object') { permissions(v); continue }
      const works = host('setting', k, JSON.stringify(v)) || ''
      if (works === '~') { unused.push(k); continue }
      if (works[0] === '~') {
        const [names, rest] = works.slice(1).split('\n')
        unused.push(names)
        v = JSON.parse(rest)
      }
      else if (works) { left.push(short(from) + ', ' + k + ': ' + works.slice(1)); continue }
      if (k === 'hooks') {
        const n = Object.values(v).reduce((n, groups) => n + (Array.isArray(groups) ? groups : []).reduce((n, g) => n + words((g || {}).hooks).length, 0), 0)
        const note = 'none runs until you look at them and approve them: /hooks'
        one('hooks', [{ key: ['hooks'], value: v, merge: true }], { notes: [n + ' on ' + Object.keys(v).join(', '), note, 'scripts stay where they are'], after: [note] })
      } else if (k in COMMANDS) {
        const c = typeof v === 'string' ? v : String((v || {}).command || '')
        simple([k], v, k, [c, COMMANDS[k]])
      } else if (k === 'model') {
        const to = typeof v === 'string' ? v.replace(/\[1m\]$/, '') : v
        one(k, [{ key: [k], value: to }], { unsure: true, notes: [String(to) + (to === v ? '' : ' (without [1m]: the size of the window comes from the provider)'), 'not marked: it needs a provider that has it'] })
      } else simple([k], v, k)
    }
    if (plain.length) one(plain.map(([n]) => n).join(', '), plain.map(([, e]) => e), { notes: plain.map(([n, e]) => n + ' = ' + JSON.stringify(e.value).slice(0, 200)) })
    if (unused.length) left.push(short(from) + ', without effect here: ' + unused.join(', '))

    function permissions(p) {
      const lists = ['allow', 'ask', 'deny', 'additionalDirectories']
      for (const k of Object.keys(p).sort()) {
        const v = p[k], name = 'permissions.' + k
        if (lists.includes(k) && Array.isArray(v)) {
          if (!v.length) continue
          const hints = k === 'additionalDirectories' ? [] : v.map(r => host('rule', k, String(r))).filter(Boolean)
          const edit = { key: ['permissions', k], value: v, merge: true }
          const most = goes(edit) ? v.length : 5 // what a repository brings along is shown whole
          const shown = []
          for (let i = 0; i < Math.min(most, v.length); i += 5) shown.push(v.slice(i, Math.min(i + 5, most)).join(', '))
          if (v.length > most) shown[shown.length - 1] += ' and ' + (v.length - most) + ' more'
          one(name, [edit], { notes: [...shown, ...hints.slice(0, most)] })
          continue
        }
        const works = host('setting', 'permissions', JSON.stringify({ [k]: v })) || ''
        if (works[0] === '~') unused.push(name)
        else if (works) left.push(short(from) + ', ' + name + ': ' + works.slice(1))
        else if (k === 'defaultMode' && v === 'bypassPermissions') one(name, [{ key: ['permissions', k], value: v }], { unsure: true, notes: ['not marked: nothing asks you any more'] })
        else simple(['permissions', k], v, name)
      }
    }

    function env(m) {
      const none = [], keys = []
      for (const name of Object.keys(m || {}).sort()) {
        const v = String(m[name]), to = host('env', name)
        if (to === '-') none.push(name)
        else if (v && !v.startsWith('$') && (NAMED.test(name) && !/^[A-Z_]*(?:MAX|DISABLE|ENABLE)[A-Z_]*$/.test(name) || PLAIN_KNOWN.test(v) || random(v))) keys.push(name)
        else simple(['env', to], v, to === name ? 'env.' + name : 'env.' + to + ' (there ' + name + ')')
      }
      if (keys.length) left.push(short(from) + ', env: ' + keys.join(', ') + (keys[1] ? ' may be keys and were not copied. Set them in' : ' may be a key and was not copied. Set it in') + ' your shell, or with: onlybash config set env.NAME')
      if (none.length) left.push(short(from) + ', env: ' + none.join(', ') + ' of Claude Code: no counterpart here')
    }
  }

  function claude() {
    const usual = place.home + '/.claude', home = place.claude || usual
    const dir = project ? top + '/.claude' : home
    const state = JSON.parse(host('claude', place.claude ? home + '/.claude.json' : place.home + '/.claude.json', place.project || '') || '{}')
    if (state.bad) { if (!project) left.push('~/.claude.json: ' + state.bad) }
    const file = json(dir + '/settings.json')
    if (!project) {
      settings(dir + '/settings.json', own + '/settings.json', { ...state.global, ...file })
      servers('~/.claude.json', state.servers, [], 'http', s => s, true)
      const keys = read(dir + '/keybindings.json')
      if (keys) add({ kind: 'key bindings', name: 'keybindings.json', from: dir + '/keybindings.json', to: own + '/keybindings.json', text: keys,
        notes: ['/keybindings says which of them do nothing here'] }, [['keybindings.json', keys]])
      // These are read where they are, but only in the usual folder.
      const there = ['CLAUDE.md', 'rules', 'skills', 'commands', 'agents', 'output-styles', 'themes', 'workflows', 'agent-memory']
        .filter(n => n === 'CLAUDE.md' ? host('read', home + '/' + n, false) : list(home + '/' + n).some(([f]) => f[0] !== '.'))
      if (there.length && home === usual) asIs.push(...there.map(n => '~/.claude/' + n))
      else if (there.length) left.push(short(home) + ': ' + there.join(', ') + ' are read from ~/.claude only. Link or copy them there')
      if (list(home).length) left.push('Claude Code\'s login: sign in here with onlybash auth login anthropic')
    } else {
      settings(dir + '/settings.json', top + '/.onlybash/settings.json', file, top + '/.onlybash/settings.local.json')
      const path = dir + '/settings.local.json', mine = json(path)
      if (Object.keys(mine).length) {
        const why = host('own', path)
        why ? leave(path, why) : settings(path, top + '/.onlybash/settings.local.json', mine)
      }
      servers('~/.claude.json, this project', state.local, [], 'http', s => s, true, top + '/.onlybash/settings.local.json')
      for (const n of ['CLAUDE.md', 'CLAUDE.local.md', '.mcp.json']) readAsIs(top + '/' + n)
      for (const n of ['CLAUDE.md', 'rules', 'skills', 'commands', 'agents', 'output-styles', 'workflows', 'agent-memory']) {
        if (n === 'CLAUDE.md' ? host('read', dir + '/' + n, true) : list(dir + '/' + n).length) asIs.push('.claude/' + n)
      }
      notes(home)
    }
    plugins(dir + '/settings.json', file)
  }

  // notes offers what Claude Code learned about the project, as long as
  // OnlyBash has learned nothing.
  function notes(home) {
    if (!place.notes || !place.repo) return
    const name = place.repo.replace(/[^A-Za-z0-9]/g, '-'), dir = home + '/projects/' + name + '/memory'
    const was = project
    project = false // they are the person's
    try {
      const all = files(dir, '.md')
      if (name.length > 200 || !all.length) return
      if (list(place.notes).length) return leave(dir, 'OnlyBash has notes about this project already, in ' + short(place.notes))
      add({ kind: 'notes', name: 'about this project', from: dir, to: place.notes, files: all.map(n => ({ name: n, from: dir + '/' + n, run: false })),
        notes: [all.length + ' files that Claude Code wrote for itself; the agent reads them from now on (/memory)'] }, all.map(n => [n, (host('read', dir + '/' + n, false) || '+').slice(1)]))
    } finally {
      project = was
    }
  }

  // plugins names those that were on: installing asks about each.
  function plugins(from, all) {
    const on = Object.keys(all.enabledPlugins || {}).filter(k => all.enabledPlugins[k]).sort()
    if (!on.length) return
    const markets = all.extraKnownMarketplaces || {}
    const add = Object.keys(markets).sort().map(k => (markets[k] || {}).source || {}).map(s => s.repo || s.url || s.path).filter(s => typeof s === 'string' && !keyLine(s) && !/\/\/[^/]*@/.test(s))
    left.push(short(from) + ', plugins: each is installed here anew, after you looked at it: ' +
      [...add.map(s => '/plugin marketplace add ' + s), ...on.map(p => '/plugin install ' + p)].join(' · '))
  }

  // --- The others

  function codex() {
    const usual = top + '/.codex'
    const dir = !project && place.codex || usual
    if (project) {
      readAsIs(top + '/AGENTS.md')
      instructions(top + '/AGENTS.override.md', top)
    } else {
      dir === usual ? readAsIs(dir + '/AGENTS.md') : instructions(dir + '/AGENTS.md', own)
      instructions(dir + '/AGENTS.override.md', own)
      for (const f of files(dir + '/prompts', '.md')) {
        const [meta, body] = split(dir + '/prompts/' + f) || []
        if (!meta) continue
        const named = []
        // Codex counts from 1, and $$ is a $.
        const text = still(body).replace(/\$(?:\$(\w*)|([1-9])\b|([A-Z][A-Z0-9_]*)\b)/g, (m, dollar, n, name) => {
          if (n) return '$' + (n - 1)
          if (name && name !== 'ARGUMENTS' && !named.includes(name)) named.push(name)
          return name ? m : dollar ? '\\$' + dollar : '$'
        })
        command(dir + '/prompts/' + f, f.slice(0, -3), doc(text, { description: quote(meta.description), 'argument-hint': quote(meta['argument-hint']), arguments: named.join(' ') }),
          named.length ? ['arguments are given by their place here, not as NAME=value: ' + named.join(' ')] : [])
      }
    }
    servers(dir + '/config.toml', (readTOML(dir + '/config.toml') || {}).mcp_servers, [], 'http', s => s)
    for (const f of files(dir + '/agents', '.toml')) {
      const from = dir + '/agents/' + f, m = readTOML(from)
      const effort = m && m.model_reasoning_effort
      if (m) {
        agent(from, m.name, m.description, m.developer_instructions, m, ['name', 'description', 'developer_instructions', 'model_reasoning_effort', 'sandbox_mode'],
          { effort: /^(?:low|medium|high|xhigh)$/.test(effort) && effort, permissionMode: m.sandbox_mode === 'read-only' && 'plan' })
      }
    }
    skills(top + '/.agents/skills')
  }

  const TOOLS = { __proto__: null, '*': '*', read_file: 'Read', read_many_files: 'Read', grep_search: 'Grep', search_file_content: 'Grep', glob: 'Glob', list_directory: 'LS',
    run_shell_command: 'Bash', replace: 'Edit', write_file: 'Write', web_fetch: 'WebFetch', google_web_search: 'WebSearch', write_todos: 'TodoWrite', 'mcp_*': 'mcp__*' }

  function gemini() {
    const dir = (!project && place.gemini || top) + '/.gemini'
    const settings = json(dir + '/settings.json')
    const named = (settings.context || {}).fileName
    if (named) context = [].concat(named)
    for (const name of context) {
      if (!validPart(name)) continue
      if (project && /^(?:AGENTS|CLAUDE)\.md$/.test(name)) readAsIs(top + '/' + name)
      else instructions((project ? top : dir) + '/' + name, project ? top : own)
    }
    servers(dir + '/settings.json', settings.mcpServers, words((settings.mcp || {}).excluded), 'sse',
      s => s.replace(/\$([A-Za-z_]\w*)|%([A-Za-z_]\w*)%/g, (m, a, b) => '${' + (a || b) + '}'))
    for (const f of files(dir + '/commands', '.toml', true)) {
      const from = dir + '/commands/' + f, m = readTOML(from)
      if (!m) continue
      const [text, notes] = geminiPrompt(String(m.prompt || ''))
      command(from, f.slice(0, -5), doc(text, { description: quote(m.description) }), notes)
    }
    for (const f of files(dir + '/agents', '.md')) {
      const from = dir + '/agents/' + f
      const [meta, body] = split(from) || []
      if (!meta) continue
      if (meta.kind && meta.kind !== 'local') { leave(from, 'is a remote agent'); continue }
      const tools = [], have = { ...meta }
      for (const t of values(meta.tools)) {
        const server = /^mcp_([A-Za-z0-9-]+)_\*$/.exec(t)
        const to = server ? 'mcp__' + server[1] + '__*' : TOOLS[t]
        to ? tools.push(to) : have['the tool ' + t] = 1
      }
      if ('tools' in meta && !tools.length) { leave(from, 'none of its tools is known here, and without a list it would have all'); continue }
      agent(from, meta.name, meta.description, body, have, ['name', 'description', 'kind', 'tools', 'max_turns'],
        { tools: tools.join(', '), maxTurns: /^[1-9]\d{0,5}$/.test(meta.max_turns) && meta.max_turns })
    }
    skills(dir + '/skills')
    skills(top + '/.agents/skills')
  }

  function geminiPrompt(s) {
    const fill = s => noPlaces(s).replace(/@\{([^{}\s]+)\}/g, '@$1').replace(/\{\{args\}\}/g, '$ARGUMENTS')
    const notes = []
    let out = ''
    for (;;) {
      const at = s.indexOf('!{')
      out += fill(still(at < 0 ? s : s.slice(0, at)))
      if (at < 0) return [out, notes]
      s = s.slice(at + 2)
      let end = 0
      for (let depth = 1; end < s.length; end++) {
        if (s[end] === '{') depth++
        if (s[end] === '}' && --depth === 0) break
      }
      const cmd = s.slice(0, end).trim()
      if (end < s.length && cmd && !/[`\n]/.test(cmd)) {
        out += (/\S$/.test(out) ? ' ' : '') + '!`' + fill(cmd) + '`'
        s = s.slice(end + 1)
        notes[0] = 'runs shell commands, as it did there'
      } else {
        out += '! {'
        notes[1] = 'a !{command} in it cannot be written here and is only text'
      }
    }
  }

  // values are the items of a frontmatter's value: a, b or [a, "b"].
  const values = v => ((v || '').replace(/^\[([^]*)\]$/, '$1').match(/(?:\{[^}]*\}|[^,{])+/g) || []).map(s => s.trim().replace(/^(["'])(.*)\1$/, '$2')).filter(Boolean)
  const yes = v => /^(?:true|yes|on)$/i.test(v || '')

  function cursor() {
    const dir = top + '/.cursor'
    servers(dir + '/mcp.json', json(dir + '/mcp.json').mcpServers, [], 'http', s => s.replace(/\$\{env:(\w+)\}/g, '${$1}')
      .replace(/\$\{userHome\}/g, () => place.home).replace(/\$\{workspaceFolder\}/g, '.').replace(/\$\{(?:pathSeparator|\/)\}/g, '/'))
    for (const f of files(dir + '/commands', '.md', true)) {
      const [meta, body] = split(dir + '/commands/' + f) || []
      if (meta) command(dir + '/commands/' + f, f.slice(0, -3), doc(noPlaces(still(body)), { description: quote(meta.description) }), [])
    }
    for (const f of files(dir + '/agents', '.md')) {
      const [meta, body] = split(dir + '/agents/' + f) || []
      if (!meta) continue
      const free = !meta.readonly || /^(?:false|no|off)$/i.test(meta.readonly)
      agent(dir + '/agents/' + f, meta.name || f.slice(0, -3), meta.description, body, meta, ['name', 'description', 'readonly', 'is_background'],
        { permissionMode: !free && 'plan', background: yes(meta.is_background) && 'true' })
    }
    if (project) {
      for (const f of files(dir + '/rules', '.mdc', true)) rule(dir + '/rules/' + f, f.slice(0, -4))
      readAsIs(top + '/AGENTS.md')
    }
    skills(dir + '/skills')
    skills(top + '/.agents/skills')
  }

  // rule offers a rule for every task or for some files as a rule, any other
  // as a skill, which the model or the person picks.
  function rule(from, name) {
    const [meta, body] = split(from) || []
    if (!meta) return
    if (!name.split('/').every(validPart)) return leave(from, "a rule's name has letters, digits, . - and _ only")
    const raw = [[base(from), read(from)]], always = yes(meta.alwaysApply), globs = values(meta.globs)
    if (always || globs.length) {
      return add({ kind: 'rule', name, from, to: own + '/rules/' + name + '.md', text: doc(body, { paths: !always && globs.map(g => '\n  - ' + quote(g)).join('') }) }, raw)
    }
    const skill = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
    if (!validSkill(skill)) return leave(from, 'gives no name for a skill')
    const about = quote(meta.description)
    add({ kind: 'skill', name: skill, from, to: own + '/skills/' + skill + '/SKILL.md',
      text: doc(noPlaces(still(body)), { name: skill, description: about || quote('The rule ' + name), 'disable-model-invocation': !about && 'true' }),
      notes: [about ? 'it applies when the model finds it fitting' : 'it applies when you type /' + skill] }, raw)
  }

  if (!sources) return toml // for its test
  for (project of [false, true]) {
    if (project && !place.project) break
    top = project ? place.project : place.home
    own = project ? top + '/.onlybash' : place.own
    for (const s of sources) {
      try {
        ({ claude, codex, gemini, cursor })[s]()
      } catch (e) {
        left.push(s + ': its files are not as expected; some may be missing here')
      }
    }
  }
  const rest = asIs.map(s => 'OnlyBash reads ' + s + ' as it is.')
  if (same) rest.push('There already: ' + same)
  rest.push(...left.map(s => 'Left out: ' + s))
  if (!items.length) rest.unshift('Nothing to import from ' + sources.join(', ') + '.')
  const last = rest.map(shown).join('\n')
  return JSON.stringify({ items, rest: last,
    text: items.map((it, i) => (i + 1 + '').padStart(3) + '  ' + it.title + '\n' + it.lines.replace(/^/gm, '     ') + '\n').join('') + last })
})
