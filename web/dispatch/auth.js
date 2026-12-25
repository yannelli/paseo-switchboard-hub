import {masterProof} from '/master.js?dispatch=1'

export async function api(op, data = {}) {
  const response = await fetch('./api/' + op, {
    method: 'POST', mode: 'same-origin', credentials: 'same-origin', cache: 'no-store', redirect: 'error',
    headers: {'Content-Type': 'application/json'}, body: JSON.stringify(data), signal: AbortSignal.timeout(10000),
  })
  if (!response.ok) throw Object.assign(new Error('Dispatch request failed'), {status: response.status})
  return response.json()
}

// Persist only the device's non-exportable key and public identity. No board or bearer token.
function identity(value) {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open('dispatch-phone', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('identity')
    open.onerror = () => reject(open.error)
    open.onsuccess = () => {
      const db = open.result
      const tx = db.transaction('identity', value ? 'readwrite' : 'readonly')
      const store = tx.objectStore('identity')
      const request = value ? store.put(value, 'device') : store.get('device')
      tx.oncomplete = () => { db.close(); resolve(request.result) }
      tx.onabort = () => { db.close(); reject(tx.error) }
    }
  })
}

export async function signIn(replace) {
  const proof = await masterProof()
  let device = !replace && await identity()
  if (!device) {
    const keys = await crypto.subtle.generateKey({name: 'ECDH', namedCurve: 'P-256'}, false, ['deriveBits'])
    const key = btoa(String.fromCharCode(...new Uint8Array(await crypto.subtle.exportKey('raw', keys.publicKey))))
    const {id} = await api('pair', {proof, key})
    device = {id, key, privateKey: keys.privateKey}
    await identity(device)
  } else {
    const {id} = await api('unlock', {proof, key: device.key})
    if (id !== device.id) throw new Error('Device changed')
  }
  return device
}

export async function notifications(registration, {vapid, subscribed}) {
  if (!registration?.pushManager || !globalThis.Notification) throw new Error('Install Dispatch first')
  if (!subscribed && await Notification.requestPermission() !== 'granted') throw new Error('Notifications blocked')
  const old = await registration.pushManager.getSubscription()
  if (subscribed) {
    await api('notifications', {subscription: null})
    await old?.unsubscribe()
    return
  }
  const key = Uint8Array.from(atob(vapid.replace(/-/g, '+').replace(/_/g, '/')), c => c.charCodeAt(0))
  const sub = old || await registration.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: key})
  const {keys, endpoint} = sub.toJSON()
  await api('notifications', {subscription: {keys, endpoint}, prefs: {timezone: Intl.DateTimeFormat().resolvedOptions().timeZone}})
}
