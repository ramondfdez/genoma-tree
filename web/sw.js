// Service worker: permite instalar la app y abrirla sin conexión (la interfaz; los datos viven en IndexedDB).
const CACHE = 'genoma-tree-v36'
const SHELL = ['./', 'index.html', 'login.html', 'cuenta.html', 'css/styles.css', 'css/login.css', 'css/cuenta.css', 'js/app.js', 'js/store.js', 'js/gtree.js', 'js/login.js', 'js/cuenta.js', 'icons/icon.svg']

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(SHELL)).then(() => self.skipWaiting()))
})

self.addEventListener('activate', (event) => {
  event.waitUntil(caches.keys().then((keys) => Promise.all(keys.filter((key) => key !== CACHE).map((key) => caches.delete(key)))).then(() => self.clients.claim()))
})

self.addEventListener('fetch', (event) => {
  const request = event.request
  const url = new URL(request.url)
  const sensitive = /\/(api|documentos)\//.test(url.pathname) || url.pathname.endsWith('/familia.json')
  if (request.method !== 'GET' || url.origin !== location.origin || sensitive) return
  // Red primero (siempre la última versión); la caché solo sirve si no hay conexión.
  event.respondWith(
    fetch(request)
      .then((response) => {
        if (response.ok) {
          const copy = response.clone()
          caches.open(CACHE).then((cache) => cache.put(request, copy))
        }
        return response
      })
      .catch(() => caches.match(request, { ignoreSearch: true }).then((hit) => hit || caches.match('index.html'))),
  )
})
