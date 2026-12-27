import {age, button, dialog, el, field, form, input, keyedRows, modal, notify, select, stamp} from './ui.js'
import {tokenSettings} from './tokens.js'
import {stale} from './model.js'
import {fingerprint} from './device.js'

function section(title, description, ...children) {
  return el('section', 'setting', el('div','',el('h2','',title), el('p','muted',description)),
    el('div','panel stack',...children))
}
export function hosts(app) {
  const empty = el('p','empty','No shared projects with other devices.')
  const list = el('div','sheet',el('h1','','Hosts'),empty)
  function device(peer) {
    const notes = Object.assign(el('textarea'), {rows: 2, maxLength: 4000, value: app.notes.get(peer.id) || ''})
    const save = form(() => app.run(async () => {
      if (notes.value.trim()) app.notes.set(peer.id, notes.value)
      else app.notes.delete(peer.id)
      await app.persist({notes: app.notes})
      notify('Saved on this device.')
    }), field('Personal notes · This device only', notes), button('Save notes'))
    const info = el('span')
    const presence = el('span')
    const description = el('p','body')
    const projects = el('div')
    const panel = section(peer.name,info,
      el('div','bar',presence,button('Fingerprint', () => app.run(async () =>
        modal(peer.name, el('code','',await fingerprint(peer.key)))), 'quiet')),description,projects,save)
    let previous
    panel.update = current => {
      peer = current
      const away = app.offline || stale(peer)
      const key = JSON.stringify([peer.name,peer.kind,peer.platform,peer.tags,peer.description,peer.projects,away,away && age(peer.seen)])
      if (previous === key) return
      previous = key
      panel.querySelector('h2').textContent = peer.name
      info.textContent = [peer.kind === 'host' ? 'Host' : 'Browser', peer.platform, ...(peer.tags || [])].filter(Boolean).join(' · ')
      description.hidden = !peer.description
      description.textContent = peer.description || ''
      presence.className = away ? 'warning' : ''
      presence.textContent = away ? `Last seen: ${age(peer.seen)}` : 'Online'
      projects.replaceChildren(...Object.entries(peer.projects).map(([project,access]) =>
        el('div','bar project',project,el('span','muted',access === 'full' ? 'Full access' : 'Read only'))))
    }
    return panel
  }
  const devices = keyedRows(list,peer => peer.id,device)
  list.update = () => {
    const {peers} = app.cache.state
    devices(peers)
    empty.hidden = peers.length > 0
  }
  list.update()
  return list
}
function toggle(title, checked) {
  const box = input({type:'checkbox', checked: Boolean(checked)})
  return {box, row: el('label','bar check',title,box)}
}
function notifications(app) {
  const {vapid} = app.cache.state
  const supported = 'PushManager' in window && 'serviceWorker' in navigator && 'Notification' in window && vapid
  if (!supported) return section('Notifications', 'Off', el('p','', !vapid ? 'Push is not configured on the hub.' :
    'Push is unavailable here. On iPhone, open Switchboard from the Home Screen.'))
  const prefs = app.prefs || {}
  const enabled = toggle('Push notifications', prefs.enabled && Notification.permission === 'granted')
  const digest = toggle('Digest', prefs.digest)
  const hours = Array.from({length:24}, (_,i) => [i, `${String(i).padStart(2,'0')}:00`])
  const start = select('Quiet from', hours, prefs.quietStart)
  const end = select('Until', hours, prefs.quietEnd)
  const muted = el('details','',el('summary','','Mute projects'))
  const projects = keyedRows(muted,project => project,project => {
    const {box,row} = toggle(project,prefs.mutedProjects?.includes(project))
    box.value = project
    return row
  })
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
      mutedProjects:[...muted.querySelectorAll(':checked')].map(box => box.value)}
    await app.client.notifications(on ? subscription.toJSON() : null, values)
    if (!on && subscription) await subscription.unsubscribe()
    app.prefs = {...values, enabled:on}
    await app.persist({prefs:app.prefs})
    notify('Preferences saved.')
  }, 'Could not update notifications.'), enabled.row, digest.row,
  el('div','pair',field('Quiet from',start),field('Until',end)),el('p','muted',`${timezone} · Equal times disable quiet hours.`),
  muted, button('Save preferences', null, 'primary'))
  const panel = section('Notifications', 'Only generic inbox alerts appear on the lock screen.', editor)
  panel.update = () => {
    const names = Object.keys(app.cache.state.self.projects)
    projects(names)
    muted.hidden = !names.length
  }
  return panel
}

function passkeys(app) {
  const {state} = app.cache
  const {passkey} = state
  const enroll = button('Add passkey', () => app.run(async () => {
    if (app.offline) return notify('Reconnect to add a passkey.')
    await app.client.enroll()
    await app.persist({protected:true})
    await app.refresh()
    notify('Passkey added.')
  }, 'Could not add passkey. Check browser support.'))
  return section('Passkey', 'Unlock on each launch. An internet connection is required.',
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
}

export function settings(app) {
  const {self} = app.cache.state
  const key = el('code')
  app.run(async () => { key.textContent = await fingerprint(self.key) })
  const tokens = tokenSettings(app)
  const synced = el('p')
  const projects = el('div')
  let access = passkeys(app)
  let alerts = notifications(app)
  let previous = app.cache.state, lastDisplay
  const sheet = el('div','sheet',el('h1','','Settings'),
    section(self.name, location.host, synced, key, projects),
    section('Agent tokens', 'Use the MCP URL for HTTP clients and the hub URL for Pi.', tokens),access,alerts,
    section('Keyboard','Inbox shortcuts',el('p','','/ Search · C Compose · J / K Move · R Reply · Esc Back')),
    section('Local data','Remove this pairing, notes and offline history.',button('Forget device', () => {
      modal('Forget this device?', el('p','','You will need a new code to pair again.'),
        button('Forget device', () => app.run(async () => { dialog.close(); await app.forget() }), 'danger'))
    }, 'danger')))
  sheet.update = () => {
    const {state} = app.cache
    tokens.update()
    const time = stamp(app.cache.synced)
    const display = JSON.stringify([state.self.name,state.self.projects,state.passkey,state.masterAvailable,Boolean(state.vapid),time])
    if (lastDisplay === display) return
    lastDisplay = display
    sheet.querySelector('h2').textContent = state.self.name
    synced.textContent = `Last synced ${time}`
    projects.replaceChildren(...Object.entries(state.self.projects).map(([name, mode]) =>
      el('div','bar',name,el('span','muted',mode === 'full' ? 'Full access' : 'Read only'))))
    if (previous.passkey !== state.passkey || previous.masterAvailable !== state.masterAvailable) {
      const next = passkeys(app)
      access.replaceWith(next)
      access = next
    }
    if (Boolean(previous.vapid) !== Boolean(state.vapid)) {
      const next = notifications(app)
      alerts.replaceWith(next)
      alerts = next
    }
    alerts.update?.()
    previous = state
  }
  sheet.update()
  return sheet
}
