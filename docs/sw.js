/* 화면 파일만 저장해 둬요. 화면을 고치면 VERSION을 올리세요. 같은 주소의 다른 앱 캐시는 건드리지 않아요. */
const VERSION = 'videodamgi-1.0.0';
const SHELL = ['./', 'app.css', 'app.js', 'manifest.webmanifest', 'icons/icon.svg', 'icons/icon-192.png'];
self.addEventListener('install', e => e.waitUntil(caches.open(VERSION).then(c => c.addAll(SHELL)).then(() => self.skipWaiting())));
self.addEventListener('activate', e => e.waitUntil(caches.keys()
  .then(ks => Promise.all(ks.filter(k => k.startsWith('videodamgi-') && k !== VERSION).map(k => caches.delete(k))))
  .then(() => self.clients.claim())));
self.addEventListener('fetch', e => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || u.pathname.includes('/api/') || u.pathname.endsWith('.exe')) return;
  e.respondWith(fetch(e.request).then(r => {
    if (r.ok && !u.search) { const copy = r.clone(); e.waitUntil(caches.open(VERSION).then(c => c.put(e.request, copy))); }
    return r;
  }).catch(async () => (await caches.match(e.request, { ignoreSearch: true })) || (e.request.mode === 'navigate' ? caches.match('./') : Response.error())));
});
