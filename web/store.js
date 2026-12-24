const database = new Promise((resolve, reject) => {
  const request = indexedDB.open('switchboard', 1)
  request.onupgradeneeded = () => request.result.createObjectStore('local')
  request.onerror = () => reject(request.error)
  request.onsuccess = () => resolve(request.result)
})

async function transaction(mode, run) {
  const db = await database
  return new Promise((resolve, reject) => {
    const tx = db.transaction('local', mode)
    const request = run(tx.objectStore('local'))
    tx.oncomplete = () => resolve(request?.result)
    tx.onabort = () => reject(tx.error || new Error('Device changed'))
  })
}

export function load(key) {
  return transaction('readonly', store => store.get(key))
}

// A request completing in an old tab must never restore a revoked pairing.
export function save(id, values) {
  return transaction('readwrite', store => {
    const previous = store.get('credentials')
    previous.onsuccess = () => {
      if (previous.result?.id !== id) return store.transaction.abort()
      for (const [key, value] of Object.entries(values)) store.put(value, key)
    }
  })
}

export function clear(id, keepCredentials = false) {
  return transaction('readwrite', store => {
    const previous = store.get('credentials')
    previous.onsuccess = () => {
      if (previous.result?.id !== id) return
      store.clear()
      if (keepCredentials) store.put(previous.result, 'credentials')
    }
  })
}
