import {pair, connect, fingerprint} from './device.js'
import {masterProof} from './master.js'
import {clear, load, save} from './store.js'
import {accessKey, displayKey, merge, markerKey, writable} from './model.js'
import {main, dialog, el, button, input, field, form, logo, notify, badge} from './ui.js'
import {workspace} from './workspace.js'

let code = new URLSearchParams(location.hash.slice(1)).get('pair') || ''
if (location.hash) history.replaceState(null, '', '/')
const channel = 'BroadcastChannel' in window ? new BroadcastChannel('switchboard') : null
if (channel) channel.onmessage = event => {
  if (event.data === 'removed') location.reload()
  else if (event.data === 'paused' && app.cache) {
    stop()
    app.cache = null
    gate('Access paused', button('Retry', refresh, 'primary'), removeButton())
  }
}
const app = {run, refresh, send, mark, forget, persist, protect, offline: false}
let credentials, rendered, watch, page, timer, syncing, repeat, locked, epoch = 0

function gate(title, ...content) {
  if (dialog.open) dialog.close()
  page = null
  main.className = 'gate'
  main.replaceChildren(el('section', 'stack', el('header', 'brand', logo(), 'Switchboard'), el('h1', '', title), ...content))
}
function pairing(reason) {
  const name = input({required: true, maxLength: 40, pattern: '[a-zA-Z0-9\\-]+', autocomplete: 'off',
    value: /iPhone|iPad/.test(navigator.userAgent) ? 'iphone' : 'browser', title: 'Letters, digits and hyphens'})
  const digits = input({required: true, value: code, inputMode: 'numeric', autocomplete: 'one-time-code',
    pattern: '[0-9]{4}-?[0-9]{4}', placeholder: '0000-0000', maxLength: 9})
  code = ''
  const login = enroll => run(async () => {
    if (!name.reportValidity() || (enroll && !digits.reportValidity())) return
    const proof = await masterProof(enroll ? digits.value : undefined)
    const device = name.value === 'browser' || name.value === 'iphone' ? name.value + '-' + crypto.randomUUID().slice(0, 6) : name.value
    const {session, ...result} = await pair(location.origin, '', device, 'browser', proof)
    await save(undefined, {credentials: result, protected: true})
    digits.value = ''
    await start(result, session)
  }, enroll ? 'Check the setup code in Manage hub. If used, request a new one.' : 'Check your passkey and choose a unique device name.')
  gate('Pair this device', el('p', 'muted', location.host), reason && el('p', 'warning', reason),
    form(() => run(async () => {
      const result = await pair(location.origin, digits.value, name.value, 'browser')
      await save(undefined, {credentials: result})
      digits.value = ''
      await start(result)
    }, 'Pairing failed. Check the code and device name.'),
    field('Device name', name), button('Sign in with passkey', () => login(false), 'primary'),
    field('Hub pairing code', digits), button('Pair device', null),
    button('Set up master passkey', () => login(true), 'quiet')),
    el('p', 'muted', 'On iPhone, use Share → Add to Home Screen. Sign in from the installed app.'))
}
function stop() {
  epoch++
  clearTimeout(timer)
  watch?.()
  watch = null
  badge(0)
  syncing = null
  rendered = null
}
async function forget(reason) {
  stop()
  gate('Removing local data…')
  await clear(credentials.id)
  channel?.postMessage('removed')
  credentials = null
  app.client = null
  app.cache = null
  pairing(reason)
}
function removeButton() {
  return button('Forget device', () => {
    if (confirm('Remove this pairing and all local data?')) run(() => forget())
  }, 'quiet')
}
async function access(status) {
  if (status === 401) return forget('Access revoked. Pair again to reconnect.')
  if (status === 423) {
    stop()
    locked = true
    const unlock = async master => {
      try {
        if (master) await app.client.unlockMaster(await masterProof())
        else await app.client.unlock()
        locked = false
        await refresh()
      } catch (error) {
        if (error.status === 401) return forget('Access revoked.')
        notify('Could not unlock. Check your passkey.')
      }
    }
    gate('Unlock Switchboard', button('Use passkey', () => unlock(credentials.master), 'primary'),
      !credentials.master && button('Use master passkey', () => unlock(true)), removeButton())
    await persist({protected: true})
    return
  }
  if (status === 409) {
    stop()
    timer = setTimeout(refresh, 5000)
    gate('Waiting for approval', el('p', '', `Strict mode: compare this fingerprint for ${credentials.name} in Paseo → Network → Manage hub.`),
      el('code', '', await fingerprint(credentials.key)), button('Check approval', refresh, 'primary'), removeButton())
    return
  }
  stop()
  app.cache = null
  app.marks.clear()
  app.notes.clear()
  gate(status === 403 ? 'Access paused' : 'Hub locked', button('Retry', refresh, 'primary'), removeButton())
  await clear(credentials.id, true)
  channel?.postMessage('paused')
  timer = setTimeout(refresh, 30000)
}
async function run(task, message = 'Could not save. Try again.') {
  const version = epoch
  try { return await task() } catch (error) {
    if (epoch !== version) return
    console.warn('Switchboard:', error.name, error.status)
    if (credentials && [401, 403, 409, 423, 503].includes(error.status)) {
      await access(error.status)
    } else notify(message)
  }
}
// Keep only a replay cursor for agent copies. They require live access to both hosts.
function offlineCache(cache) {
  const first = cache.events.find(event => event.kind === 'observe')
  if (!first) return cache
  return {...cache, observeSeq:cache.observeSeq ?? first.seq, events:cache.events.filter(event => event.kind !== 'observe')}
}
async function protect(code) {
  const client = app.client
  const current = credentials
  const proof = await masterProof(code)
  if (client !== app.client) return
  await client.unlockMaster(proof)
  if (client !== app.client) return
  if (!app.cache.state.passkey) {
    credentials = {...current, master: true}
    await persist({credentials, protected: true})
  }
  await refresh()
}
function persist(values) {
  if (values.cache) values.cache = offlineCache(values.cache)
  return save(credentials.id, values)
}
function show(offline) {
  app.offline = offline || !navigator.onLine
  if (app.offline) app.cache = offlineCache(app.cache)
  const key = displayKey(app.cache, app.offline)
  if (page && rendered === key) return page.tick()
  rendered = key
  if (!page) page = workspace(app)
  page.update(true)
  if (dialog.open) dialog.querySelector('form')?.dispatchEvent(new Event('sync'))
}
async function sync() {
  const version = epoch
  const state = await app.client.state()
  if (version !== epoch) return
  const old = app.cache
  const events = merge(state, old?.events || [], [])
  const cache = {state, events, after: old?.after || 0, ack: old?.ack || [], synced: old?.synced}
  const projects = Object.keys(state.self.projects)
  const acl = accessKey(state)
  cache.acl = acl
  if (old?.acl !== acl) cache.after = 0
  else cache.observeSeq = old.observeSeq
  let after = cache.after
  if (page?.observing() && cache.observeSeq) {
    after = cache.observeSeq - 1
    delete cache.observeSeq
  }
  if (old?.acl !== acl || old.state.passkey !== state.passkey) {
    if (dialog.open && !dialog.querySelector('form')) dialog.close()
    for (const key of app.notes.keys()) if (!state.peers.some(peer => peer.id === key)) app.notes.delete(key)
    for (const key of app.marks.keys()) if (!projects.includes(JSON.parse(key)[0])) app.marks.delete(key)
    app.cache = cache
    await persist({cache, notes: app.notes, marks: app.marks, protected: state.passkey})
    if (version !== epoch) return
    if (page) show(app.offline)
  }
  let size
  do {
    if (cache.ack.length) await app.client.ack(cache.ack)
    const batch = await app.client.inbox(after, state)
    if (version !== epoch) return
    size = batch.length
    cache.events = merge(state, cache.events, batch)
    cache.ack = batch.filter(event => event.to === state.self.id && !event.delivered).map(event => event.id)
    if (size) {
      after = batch.at(-1).seq
      cache.after = Math.max(cache.after, after)
    }
    cache.synced = Date.now()
    if (size || old?.ack?.length || !old?.synced || displayKey(cache, false) !== displayKey(old, false)) {
      await persist({cache})
    }
    if (version !== epoch) return
    app.cache = cache
  } while (size === 100 && version === epoch)
  if (cache.ack.length) {
    await app.client.ack(cache.ack)
    cache.ack = []
  }
  if (version !== epoch) return
  show(false)
}
function refresh() {
  if (!credentials || locked) return
  if (syncing) { repeat = true; return syncing }
  const version = epoch
  clearTimeout(timer)
  syncing = run(async () => {
    if (!watch && 'WebSocket' in window) {
      try { watch = app.client.watch(refresh) }
      catch (error) { console.warn('Watch unavailable:', error.name) }
    }
    do {
      // A bounded window folds socket open, send echoes and bursts into one read.
      await new Promise(resolve => setTimeout(resolve, 120))
      if (version !== epoch) return
      repeat = false
      try { await sync() } catch (error) {
        if (version !== epoch) return
        if (error.status) throw error
        console.warn('Sync unavailable:', error.name)
        if (app.cache?.synced) {
          app.cache.events = merge(app.cache.state, app.cache.events, [])
          show(true)
        } else gate('Sync unavailable', button('Retry', refresh, 'primary'), removeButton())
      }
    } while (repeat && version === epoch)
  }, 'Sync failed. Try again.').finally(() => {
    if (version !== epoch) return
    syncing = null
    timer = setTimeout(refresh, page && !app.offline ? 60000 : 5000)
  })
  return syncing
}
async function send(message) {
  if (app.offline || !writable(app.cache.state, message.project)) throw new Error('Read only')
  if (new TextEncoder().encode(JSON.stringify(message.body)).length > 24576) throw new Error('Message too long')
  const event = await app.client.send({source: 'owner', ...message})
  if (app.cache && !locked) {
    app.cache.events = merge(app.cache.state, app.cache.events, [event])
    await persist({cache:app.cache})
    if (page) show(app.offline)
  }
  return event
}
async function mark(group, kind) {
  const root = group.root
  const key = markerKey(root)
  app.marks.set(key, {...app.marks.get(key), [kind]: group.latest.created})
  await persist({marks: app.marks})
  const {state} = app.cache
  if (app.offline || !writable(state, root.project)) return
  for (const peer of state.peers) {
    if (peer.kind !== 'browser' || !Object.hasOwn(peer.projects, root.project)) continue
    await app.client.send({to: peer.id, target: 'owner', source: 'owner', project: root.project, thread: root.thread,
      kind, body: {title: kind === 'read' ? 'Read' : 'Handled', text: ''}})
  }
}
async function start(result, session) {
  credentials = result
  app.client = connect(result, session)
  app.cache = await load('cache')
  app.notes = await load('notes') || new Map()
  app.marks = await load('marks') || new Map()
  app.prefs = await load('prefs')
  locked = false
  rendered = null
  if (!session && (credentials.master || await load('protected') || app.cache?.state.passkey)) return access(423)
  await refresh()
}
window.addEventListener('offline', () => { if (page) show(true) })
window.addEventListener('online', refresh)
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh() })
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('/sw.js').catch(() => notify('Offline startup unavailable.'))
  navigator.serviceWorker.addEventListener('message', event => {
    if (event.data === 'inbox') { page?.inbox(); refresh() }
  })
}
try {
  const saved = await load('credentials')
  if (saved) await start(saved)
  else pairing()
} catch (error) {
  console.warn('Startup:', error.name)
  gate('Could not open Switchboard', el('p', '', 'Check browser storage and reload.'))
}
