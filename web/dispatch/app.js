import {dispatchBox, fingerprint} from '/device.js?dispatch=1'
import {api, signIn, notifications} from './auth.js'
import {watch} from './watch.js'
import {clear, inbox, update} from './board.js'
import {$, button, el, modal, notice} from './ui.js'

let registration, install, device, state, box, pending
let stopWatch, approvalTimer, receiptTimer, offlineTimer
let syncing = false
let again = false
const sign = $('#sign')
const gate = $('#gate')
const main = $('main')
const pair = $('#pairing')
const replacement = $('#replace')
const standalone = matchMedia('(display-mode: standalone)').matches || navigator.standalone
$('#hint').hidden = !!standalone

if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('./sw.js', {scope: './'}).then(worker => {
    registration = worker
  }).catch(() => notice('Could not install Dispatch. Reload to retry.'))
  navigator.serviceWorker.addEventListener('message', event => {
    if (event.data === 'inbox' && device) { inbox(); void refresh() }
  })
}
window.addEventListener('beforeinstallprompt', event => {
  event.preventDefault()
  install = event
  $('#install').hidden = false
})
async function installApp() {
  await install.prompt()
  install = null
  $('#install').hidden = true
}
$('#install').onclick = installApp

function disconnect() {
  stopWatch?.()
  stopWatch = null
  clearTimeout(approvalTimer)
}

function reset() {
  clearTimeout(receiptTimer)
  state = box = pending = null
  main.hidden = true
  main.inert = false
  gate.hidden = false
  clear()
}

function locked(message, replace = false) {
  disconnect()
  clearTimeout(offlineTimer)
  offlineTimer = null
  reset()
  device = null
  pair.hidden = true
  pair.replaceChildren()
  sign.hidden = false
  replacement.hidden = !replace
  $('#prompt').textContent = message
  notice()
}

async function lock() {
  locked('Unlock your project inbox.')
  try { await api('lock') }
  catch { notice('Offline. Could not end the hub session.') }
}

async function enter(replace) {
  sign.disabled = replacement.disabled = true
  try {
    device = await signIn(replace)
    sign.hidden = replacement.hidden = true
    $('#prompt').textContent = 'Checking phone access…'
    await refresh()
  } catch (error) {
    locked(error.status === 409 ? 'Approve this Dispatch browser on the hub, then retry.' :
      error.status === 401 ? 'Device no longer paired. Pair again and authorize its new fingerprint.' :
      'Sign-in failed. Check the master passkey and hub connection.', error.status === 401)
  } finally {
    sign.disabled = replacement.disabled = false
  }
}
sign.onclick = () => enter(false)
replacement.onclick = () => enter(true)

function approval(next) {
  const step = next.waiting ? 'pending' : next.candidate || ''
  if (main.hidden && !pair.hidden && pair.dataset.step === step) return
  reset()
  notice()
  pair.hidden = false
  pair.dataset.step = step
  $('#prompt').textContent = next.waiting ? 'Check this fingerprint in Manage hub and approve the Dispatch browser.' :
    next.candidate ? 'Verify the host fingerprint in Switchboard before connecting.' :
    'In Dispatch on your host, open Project settings → Phone access. Enter this fingerprint and select projects.'
  const code = el('code', next.verify || next.fingerprint)
  pair.replaceChildren(code)
  if (next.candidate) {
    pair.append(button('Connect to ' + next.name, async event => {
      event.currentTarget.disabled = true
      try { await api('approve', {host: next.candidate}); await refresh() }
      catch { locked('Host unavailable. Sign in again.') }
    }, 'primary'))
  } else pair.append(el('p', next.waiting ? 'Waiting for hub approval…' : 'Waiting for an authorized host…'))
  pair.append(button('Lock', lock))
}

function ended(revoked) {
  locked(revoked ? 'Phone access revoked.' : 'Session ended. Sign in again.', revoked)
}

async function refresh() {
  if (!device || document.hidden) return
  if (syncing) { again = true; return }
  syncing = true
  const current = device
  try {
    const next = await api('sync', {host: state?.host, version: state?.version})
    if (device !== current) return
    if (await fingerprint(current.key) !== next.fingerprint) throw new Error('Identity changed')
    if (device !== current) return
    clearTimeout(approvalTimer)
    clearTimeout(offlineTimer)
    if (offlineTimer) notice()
    offlineTimer = null
    if (!document.hidden) stopWatch ??= watch(refresh, ended)
    if (!next.host) return approval(next)
    if (next.board) {
      const channel = await dispatchBox(current.privateKey, next.key, next.version)
      if (channel.id !== next.host) throw new Error('Host changed')
      const {board, receipt} = await channel.open('board', next.board)
      if (device !== current) return
      const confirmed = pending && receipt?.id === pending.id
      const applied = confirmed && receipt.ok && pending.change
      const conflict = pending && !applied
      pending = null
      main.inert = false
      box = channel
      gate.hidden = true
      main.hidden = false
      clearTimeout(receiptTimer)
      notice()
      update(board, submit, applied)
      if (conflict) notice('Change not confirmed. Check the latest item before retrying.')
      navigator.clearAppBadge?.().catch(error => console.error('Badge update failed', error))
    } else if (pending && Date.now() >= pending.expires + 6000) {
      pending = null
      main.inert = false
      notice('Change unconfirmed. Check the item before retrying.')
    }
    delete next.board
    state = next
  } catch (error) {
    if (device !== current) return
    if (error.status === 409 && !state) {
      clearTimeout(approvalTimer)
      approvalTimer = setTimeout(refresh, 4000)
      const pin = await fingerprint(current.key)
      if (device === current) approval({waiting: true, fingerprint: pin})
      return
    }
    if (error instanceof TypeError || error.name === 'TimeoutError') {
      notice('Reconnecting…')
      offlineTimer ??= setTimeout(() => locked('Connection lost. Sign in again.'), 12000)
      disconnect()
      approvalTimer = setTimeout(refresh, 4000)
    } else ended(error.status === 401)
  } finally {
    syncing = false
    if (again) { again = false; void refresh() }
  }
}

async function submit(change) {
  if (pending || !box) return
  const current = device
  const {host, version} = state
  const request = {id: crypto.randomUUID(), expires: Date.now() + 12000, version, change}
  pending = request
  receiptTimer = setTimeout(refresh, 18100)
  $('dialog').close()
  main.inert = true
  notice('Saving…')
  try {
    const edit = await box.seal('edit', request)
    if (device !== current || pending !== request) return
    await api('sync', {host, version, edit})
  } catch (error) {
    if (device !== current || pending !== request) return
    clearTimeout(receiptTimer)
    if (error.status !== 409) return locked('Save unconfirmed. Sign in and check the item.')
    pending = null
    main.inert = false
    notice('Board changed. Review before retrying.')
    await refresh()
  }
}

$('#settings').onclick = () => {
  modal('Settings', el('strong', state.name), el('small', 'Phone fingerprint'), el('code', state.fingerprint),
    button(state.subscribed ? 'Disable notifications' : 'Enable notifications', async () => {
      $('dialog').close()
      try { await notifications(registration, state); await refresh() }
      catch { notice('Check notification permission and Home Screen installation.') }
    }), ...(install ? [button('Install Dispatch', installApp)] : []), button('Lock', lock))
}
document.addEventListener('visibilitychange', () => {
  if (document.hidden) disconnect()
  else void refresh()
})
window.addEventListener('pagehide', () => locked('Unlock your project inbox.'))
