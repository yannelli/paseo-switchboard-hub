const cache = 'dispatch-shell-3'
const urls = new Set([
  './', 'app.js', 'auth.js', 'watch.js', 'board.js', 'ui.js', 'details.js', 'style.css',
  'manifest.webmanifest', 'mark.svg', 'icon-192.png', 'icon-512.png', 'apple-touch-icon.png',
  '/device.js?dispatch=1', '/master.js?dispatch=1',
].map(path => new URL(path, self.registration.scope).href))

self.addEventListener('install', event => {
  event.waitUntil(caches.open(cache).then(shell => shell.addAll([...urls].map(url =>
    new Request(url, {cache: 'reload', credentials: 'omit'})))))
})
self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith('dispatch-shell-') && key !== cache) await caches.delete(key)
    }
    await self.clients.claim()
  })())
})
self.addEventListener('fetch', event => {
  const {request} = event
  if (request.method !== 'GET' || !urls.has(request.url) || request.headers.has('authorization')) return
  event.respondWith(caches.open(cache).then(async shell => await shell.match(request) || fetch(request)))
})
self.addEventListener('push', event => {
  event.waitUntil((async () => {
    await self.registration.showNotification('Dispatch', {
      body: 'New inbox activity', icon: '/dispatch/icon-192.png', tag: 'dispatch',
    })
    await navigator.setAppBadge?.()
  })())
})
self.addEventListener('notificationclick', event => {
  event.notification.close()
  event.waitUntil((async () => {
    const page = (await self.clients.matchAll({type: 'window'})).find(c => c.url.startsWith(self.registration.scope))
    if (!page) return self.clients.openWindow(self.registration.scope)
    page.postMessage('inbox')
    return page.focus()
  })())
})
