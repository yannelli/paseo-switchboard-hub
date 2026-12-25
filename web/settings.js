import {age, button, dialog, el, field, form, input, modal, notify, select, stamp} from './ui.js'
import {destinations, stale} from './model.js'
import {compose} from './reader.js'
import {fingerprint} from './device.js'

function section(title, description, ...children) {
  return el('section', 'setting', el('div','',el('h2','',title), el('p','muted',description)),
    el('div','panel stack',...children))
}
export function network(app) {
  const node = el('div','sheet',el('h1','','Network'))
  const empty = el('p','empty','No shared projects with other devices.')
  const cards = new Map()
  function card(peer) {
    const notes = Object.assign(el('textarea'), {rows: 2, maxLength: 4000, value: app.notes.get(peer.id) || ''})
    const save = form(() => app.run(async () => {
      if (notes.value.trim()) app.notes.set(peer.id, notes.value)
      else app.notes.delete(peer.id)
      await app.persist({notes: app.notes})
      notify('Saved on this device.')
    }), field('Personal notes · This device only', notes), button('Save notes'))
    const details = el('div','stack')
    const panel = section('', '', details, save)
    node.append(panel)
    return {panel, details}
  }
  function update() {
    const {state} = app.cache
    const routes = destinations(state)
    for (const [id, entry] of cards) {
      if (state.peers.some(peer => peer.id === id)) continue
      entry.panel.remove()
      cards.delete(id)
    }
    if (state.peers.length) empty.remove()
    else if (!empty.isConnected) node.append(empty)
    for (const peer of state.peers) {
      const entry = cards.get(peer.id) || card(peer)
      const {seen, ...profile} = peer
      const key = JSON.stringify([profile, stale(peer) && age(seen), app.offline, state.self.projects])
      if (entry.key === key) continue
      entry.key = key
      cards.set(peer.id, entry)
      entry.panel.querySelector('h2').textContent = peer.name
      entry.panel.querySelector('p').textContent = [peer.kind === 'host' ? 'Host' : 'Browser', peer.platform, ...(peer.tags || [])].filter(Boolean).join(' · ')
      entry.details.replaceChildren(
        el('div','bar',el('span', stale(peer) ? 'warning' : '', stale(peer) ? `Last seen: ${age(peer.seen)}` : 'Online'),
          button('Fingerprint', () => app.run(async () => modal(peer.name, el('code','',await fingerprint(peer.key)))), 'quiet')),
        peer.description && el('p','body',peer.description),
        ...Object.entries(peer.projects).map(([project, access]) => el('div','project',
          el('div','bar', project, el('span','muted', access === 'full' ? 'Full access' : 'Read only')),
          ...(peer.endpoints || []).filter(endpoint => endpoint.project === project).map(endpoint => {
            const route = routes.find(r => r.peer.id === peer.id && r.project === project && r.endpoint.address === endpoint.address)
            return el('div','bar', el('div','', el('span','', `${endpoint.address}@${peer.name}`),
              el('p','muted',[endpoint.title,...(endpoint.capabilities || [])].filter(Boolean).join(' · '))),
            route && !app.offline && button('Compose', () => compose(app, route)))
          }))))
    }
  }
  return {node, update}
}
function toggle(title, checked) {
  const box = input({type:'checkbox', checked: Boolean(checked)})
  return {box, row: el('label','bar check',title,box)}
}
function notifications(app) {
  const {vapid} = app.cache.state
  const supported = 'PushManager' in window && 'serviceWorker' in navigator && 'Notification' in window && vapid
  if (!supported) return {node:section('Notifications', 'Off', el('p','', !vapid ? 'Push is not configured on the hub.' :
    'Push is unavailable here. On iPhone, open Switchboard from the Home Screen.'))}
  const prefs = app.prefs || {}
  const enabled = toggle('Push notifications', prefs.enabled && Notification.permission === 'granted')
  const digest = toggle('Digest', prefs.digest)
  const hours = Array.from({length:24}, (_,i) => [i, `${String(i).padStart(2,'0')}:00`])
  const start = select('Quiet from', hours, prefs.quietStart)
  const end = select('Until', hours, prefs.quietEnd)
  const muted = new Map()
  const projects = el('details','',el('summary','','Mute projects'))
  function update() {
    const access = app.cache.state.self.projects
    for (const [project, item] of muted) {
      if (Object.hasOwn(access, project)) continue
      item.row.remove()
      muted.delete(project)
    }
    for (const project of Object.keys(access)) {
      if (muted.has(project)) continue
      const item = toggle(project, prefs.mutedProjects?.includes(project))
      muted.set(project, item)
      projects.append(item.row)
    }
    projects.hidden = !muted.size
  }
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const editor = form(() => app.run(async () => {
    if (app.offline) return notify('Reconnect to save preferences.')
    const on = enabled.box.checked
    if (on && await Notification.requestPermission() !== 'granted') return notify('Allow notifications in browser settings.')
    const registration = await navigator.serviceWorker.getRegistration()
    if (!registration?.active) return notify('Notification service unavailable.')
    const manager = registration.pushManager
    let subscription = await manager.getSubscription()
    if (on && !subscription) subscription = await manager.subscribe({userVisibleOnly:true, applicationServerKey:app.cache.state.vapid})
    const values = {quietStart:Number(start.value), quietEnd:Number(end.value), timezone, digest:digest.box.checked,
      mutedProjects:[...muted.keys()].filter(project => muted.get(project).box.checked)}
    await app.client.notifications(on ? subscription.toJSON() : null, values)
    if (!on && subscription) await subscription.unsubscribe()
    app.prefs = {...values, enabled:on}
    await app.persist({prefs:app.prefs})
    notify('Preferences saved.')
  }, 'Could not update notifications.'), enabled.row, digest.row,
  el('div','pair',field('Quiet from',start),field('Until',end)),el('p','muted',`${timezone} · Equal times disable quiet hours.`),
  projects, button('Save preferences', null, 'primary'))
  return {node:section('Notifications', 'Only generic inbox alerts appear on the lock screen.', editor), update}
}

export function settings(app) {
  let preferences = notifications(app)
  let available = Boolean(app.cache.state.vapid)
  const enroll = button('Add passkey', () => app.run(async () => {
    if (app.offline) return notify('Reconnect to add a passkey.')
    await app.client.enroll()
    await app.persist({protected:true})
    await app.refresh()
    notify('Passkey added.')
  }, 'Could not add passkey. Check browser support.'))
  const key = el('code')
  app.run(async () => { key.textContent = await fingerprint(app.cache.state.self.key) })
  const node = el('div','sheet',el('h1','','Settings'), preferences.node,
    section('Keyboard','Inbox shortcuts',el('p','','/ Search · C Compose · J / K Move · R Reply · Esc Back')),
    section('Local data','Remove this pairing, notes and offline history.',button('Forget device', () => {
      modal('Forget this device?', el('p','','You will need a new code to pair again.'),
        button('Forget device', () => app.run(async () => { dialog.close(); await app.forget() }), 'danger'))
    }, 'danger')))
  let previous, device, security
  function update() {
    const {state, synced} = app.cache
    const {self, passkey} = state
    const current = JSON.stringify([self.name, self.projects, passkey, state.masterAvailable, Boolean(state.vapid), stamp(synced)])
    if (current === previous) return
    previous = current
    if (available !== Boolean(state.vapid)) {
      available = Boolean(state.vapid)
      const old = preferences
      preferences = notifications(app)
      old.node.replaceWith(preferences.node)
    }
    preferences.update?.()
    device?.remove()
    security?.remove()
    device = section(self.name, location.host, el('p','',`Last synced ${stamp(synced)}`), key,
      ...Object.entries(self.projects).map(([name, access]) => el('div','bar',name,el('span','muted',access === 'full' ? 'Full access' : 'Read only'))))
    security = section('Passkey', 'Unlock on each launch. An internet connection is required.',
      passkey ? el('p','','Passkey enabled') : enroll,
      state.masterAvailable ? !passkey && button('Use master passkey', () =>
        app.run(() => app.protect(), 'Could not enable the master passkey.')) :
        button('Set up master passkey', () => {
          const code = prompt('Enter the 8-digit setup code from Manage hub → Master passkey.')
          if (!code) return
          app.run(async () => {
            await app.protect(code)
            notify('Master passkey saved.')
          }, 'Check the setup code and your passkey settings.')
        }))
    preferences.node.before(device, security)
  }
  return {node, update}
}
