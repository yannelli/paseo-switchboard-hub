const cache = 'switchboard-shell-10'
const assets = new Set([
  '/', '/base.css', '/workspace.css', '/app.js', '/model.js', '/store.js',
  '/device.js', '/master.js', '/ui.js', '/workspace.js', '/queue.js', '/navigation.js', '/agents.js', '/reader.js', '/settings.js', '/tokens.js',
  '/manifest.webmanifest', '/mark.svg', '/icon-192.png', '/icon-512.png', '/apple-touch-icon.png',
])

self.addEventListener('install', event => {
  event.waitUntil(caches.open(cache).then(shell => shell.addAll([...assets].map(path =>
    new Request(path, {cache: 'reload', credentials: 'omit'})))))
})
self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith('switchboard-shell-') && key !== cache) await caches.delete(key)
    }
    await self.clients.claim()
  })())
})
self.addEventListener('fetch', event => {
  const request = event.request
  const url = new URL(request.url)
  if (url.origin !== location.origin || url.pathname.startsWith('/dispatch/')) return
  if (request.method !== 'GET' || !assets.has(url.pathname) || url.search || request.headers.has('authorization')) {
    event.respondWith(fetch(request, {cache: 'no-store'}))
    return
  }
  event.respondWith(caches.open(cache).then(async shell => await shell.match(url.pathname) || fetch(request)))
})
self.addEventListener('push', event => {
  event.waitUntil((async () => {
    await self.registration.showNotification('Switchboard', {
      body: 'New inbox activity', tag: 'switchboard', icon: '/icon-192.png',
    })
    await navigator.setAppBadge?.()
  })())
})
self.addEventListener('notificationclick', event => {
  event.notification.close()
  event.waitUntil((async () => {
    const [page] = await self.clients.matchAll({type: 'window'})
    if (!page) return self.clients.openWindow('/')
    page.postMessage('inbox')
    return page.focus()
  })())
})
