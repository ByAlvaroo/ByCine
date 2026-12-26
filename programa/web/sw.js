// Guarda la parte fija de la app para que abra al instante y avise si el ordenador está apagado.
const CAJA = 'bycine-0.4';
const FIJO = ['/', '/app.css', '/tema.js', '/app.js', '/nucleo.js', '/reproductor.js', '/admin.js', '/texto.woff2', '/titulo.woff2', '/icono-192.png'];
self.addEventListener('install', e => e.waitUntil(caches.open(CAJA).then(c => c.addAll(FIJO)).then(() => self.skipWaiting())));
self.addEventListener('activate', e => e.waitUntil(caches.keys().then(l => Promise.all(l.filter(k => k !== CAJA).map(k => caches.delete(k)))).then(() => self.clients.claim())));
self.addEventListener('fetch', e => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || /^\/(api|v|img)\//.test(u.pathname)) return;
  const clave = e.request.mode === 'navigate' ? '/' : e.request;
  e.respondWith((async () => {
    const caja = await caches.open(CAJA);
    const red = fetch(e.request).then(r => { if (r.ok && e.request.mode !== 'navigate') caja.put(clave, r.clone()); return r; });
    const espera = new Promise((_, no) => setTimeout(() => no(new Error('lento')), 4000));
    try { return await Promise.race([red, espera]); }
    catch { return (await caja.match(clave)) || red; }
  })());
});
