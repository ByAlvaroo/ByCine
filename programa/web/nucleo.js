// Piezas comunes: crear elementos, hablar con el servidor, avisos, ventanas y formatos.
export const S = { me: null, boot: null, cat: null, ver: '', gente: null };

export function h(sel, props, ...kids) {
  const [tag, ...cls] = sel.split('.');
  const el = document.createElement(tag || 'div');
  if (cls.length) el.className = cls.join(' ');
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className += (el.className ? ' ' : '') + v;
    else if (k === 'style') for (const [a, b] of Object.entries(v)) el.style.setProperty(a, b);
    else if (k in el && !['list', 'form', 'role', 'width', 'height'].includes(k) && typeof v !== 'string') el[k] = v;
    else if (k === 'value') el.value = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  add(el, kids);
  return el;
}
function add(el, kids) {
  for (const k of kids) {
    if (k == null || k === false) continue;
    if (Array.isArray(k)) add(el, k);
    else el.append(k instanceof Node ? k : String(k));
  }
}
export const vaciar = (el, ...k) => { el.replaceChildren(); add(el, k); return el; };

const TRAZOS = {
  inicio: 'M3 11.5 12 4l9 7.5M5.5 9.8V20h13V9.8', cine: 'M4 5h16v14H4zM8 5v14M16 5v14M4 9.7h4M4 14.3h4M16 9.7h4M16 14.3h4',
  series: 'M3.5 7h17v12h-17zM8 3l4 4 4-4', buscar: 'M10.5 4a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM15.5 15.5 21 21', ajustes: 'M4 7h9M19 7h1M4 17h1M11 17h9M16 4.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5zM8 14.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z',
  atras: 'M15 4.5 7.5 12l7.5 7.5', sig: 'M9 4.5 16.5 12 9 19.5', cerrar: 'M5.5 5.5l13 13M18.5 5.5l-13 13', mas: 'M12 5v14M5 12h14', ok: 'M4.5 12.5l5 5 10-11',
  menos: 'M5 12h14', completa: 'M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5', reducir: 'M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5', voz: 'M4 5h16v11H11l-5 4v-4H4zM8 9h8M8 12.3h5', carpeta: 'M3 6h7l2 2.5h9V19H3z',
  pip: 'M3 5h18v14H3zM12.5 11.5h6v5h-6z', tele: 'M4 5h16v11h-3M7 16H4V5M12 14l5 6H7z', editar: 'M4 20l1-4.5L16.5 4 20 7.5 8.500 19z', ojo: 'M2.500 12S6 5.500 12 5.500 21.500 12 21.500 12 18 18.500 12 18.500 2.500 12 2.500 12zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z',
};
export function icono(n) {
  const NS = 'http://www.w3.org/2000/svg';
  const s = document.createElementNS(NS, 'svg');
  s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('aria-hidden', 'true'); s.setAttribute('class', 'ico');
  const p = document.createElementNS(NS, 'path');
  if (n === 'play' || n === 'pausa' || n === 'siguiente') {
    p.setAttribute('d', { play: 'M7 4.2v15.6a1 1 0 0 0 1.5.86l12.400-7.8a1 1 0 0 0 0-1.720L8.500 3.340A1 1 0 0 0 7 4.200z', pausa: 'M6.500 4h4v16h-4zM13.500 4h4v16h-4z', siguiente: 'M5 4.500v15l10.500-7.500zM16.500 4.500H19v15h-2.500z' }[n]);
    p.setAttribute('fill', 'currentColor');
  } else {
    p.setAttribute('d', TRAZOS[n]); p.setAttribute('fill', 'none'); p.setAttribute('stroke', 'currentColor');
    p.setAttribute('stroke-width', '1.9'); p.setAttribute('stroke-linecap', 'round'); p.setAttribute('stroke-linejoin', 'round');
  }
  s.append(p);
  return s;
}

export class Fallo extends Error { constructor(m, c, s) { super(m); this.code = c; this.status = s; } }
export async function api(ruta, datos, metodo) {
  const o = { method: metodo || (datos === undefined ? 'GET' : 'POST'), headers: { 'X-ByCine': '1' }, credentials: 'same-origin' };
  if (datos instanceof Blob) o.body = datos;
  else if (datos !== undefined) { o.body = JSON.stringify(datos); o.headers['Content-Type'] = 'application/json'; }
  if (metodo === 'BEAT') { o.method = 'POST'; o.keepalive = true; }
  let r;
  try { r = await fetch(ruta, o); } catch { throw new Fallo('No se puede conectar con el ordenador.', 'red', 0); }
  const j = await r.json().catch(() => null);
  if (!r.ok) {
    if (!j) throw new Fallo('No se puede conectar con el ordenador.', 'red', r.status);
    const f = new Fallo(j.error, j.code, r.status);
    if (['login', 'pending', 'paused', 'expired', 'blocked'].includes(j.code)) dispatchEvent(new CustomEvent('fuera', { detail: f }));
    throw f;
  }
  return j;
}

export function aviso(texto, malo) {
  const a = h('div.aviso', { class: malo ? 'malo' : '' }, texto);
  const c = document.getElementById('avisos');
  c.append(a);
  try { c.popover = 'manual'; c.hidePopover(); c.showPopover(); } catch { } // por encima de cualquier ventana abierta
  setTimeout(() => a.remove(), malo ? 6500 : 3200);
}
export const intenta = f => async (...a) => { try { return await f(...a); } catch (e) { aviso(e.message, true); } };

export function ventana(titulo, cuerpo, { ancha, alCerrar } = {}) {
  const antes = document.activeElement;
  const d = h('dialog.ventana', { class: ancha ? 'ancha' : '', 'aria-label': titulo });
  const cierra = () => d.close();
  d.append(h('header', null, h('h2', null, titulo), h('button.redondo', { onclick: cierra, 'aria-label': 'Cerrar' }, icono('cerrar'))), cuerpo);
  d.addEventListener('close', () => { d.remove(); antes?.focus?.(); alCerrar?.(); });
  d.addEventListener('mousedown', e => { if (e.target === d) cierra(); });
  document.getElementById('capas').append(d);
  d.showModal();
  return cierra;
}
export function pregunta(titulo, texto, boton) {
  return new Promise(si => {
    let r = false;
    const c = ventana(titulo, h('div.cuerpo', null, h('p', null, texto), h('div.botones', null,
      h('button.boton.principal', { onclick: () => { r = true; c(); } }, boton), h('button.boton', { onclick: () => c() }, 'Cancelar'))), { alCerrar: () => si(r) });
  });
}

export const norma = s => (s || '').toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[^a-z0-9]+/g, ' ').trim();
export const duracion = m => m >= 60 ? `${Math.floor(m / 60)} h${m % 60 ? ' ' + (m % 60) + ' min' : ''}` : `${Math.max(1, m)} min`;
export const reloj = s => { s = Math.max(0, Math.floor(s || 0)); const a = Math.floor(s / 3600), b = Math.floor(s / 60) % 60, c = String(s % 60).padStart(2, '0'); return a ? `${a}:${String(b).padStart(2, '0')}:${c}` : `${b}:${c}`; };
export const peso = b => b > 1e12 ? (b / 1e12).toFixed(1).replace('.', ',') + ' TB' : b > 1e9 ? (b / 1e9).toFixed(1).replace('.', ',') + ' GB' : Math.round(b / 1e6) + ' MB';
export const plural = (n, a, b) => `${n} ${n === 1 ? a : b}`;
export function hace(f) {
  const t = new Date(f), s = (Date.now() - t) / 1000;
  if (!f || t.getFullYear() < 2000) return 'nunca';
  if (s < 90) return 'ahora mismo';
  if (s < 3600) return `hace ${Math.round(s / 60)} min`;
  if (s < 86400) return `hace ${Math.round(s / 3600)} h`;
  if (s < 86400 * 7) return `hace ${plural(Math.round(s / 86400), 'día', 'días')}`;
  return 'el ' + t.toLocaleDateString('es-ES', { day: 'numeric', month: 'long', year: t.getFullYear() === new Date().getFullYear() ? undefined : 'numeric' });
}
const nombres = (() => { try { return new Intl.DisplayNames(['es'], { type: 'language' }); } catch { return null; } })();
export function idioma(c) {
  if (!c) return 'Sin indicar';
  if (c === 'es') return 'Español'; if (c === 'es-419') return 'Español latino';
  try { const n = nombres?.of(c); return n && n !== c ? n[0].toUpperCase() + n.slice(1) : c; } catch { return c; }
}
export const resol = r => r >= 2160 ? '4K' : r ? r + 'p' : '';

export const guarda = (k, v) => { try { v == null ? localStorage.removeItem(k) : localStorage.setItem(k, v); } catch { } };
export const lee = k => { try { return localStorage.getItem(k); } catch { return null; } };

// Imágenes
export const foto = (n, t = 'w185') => n ? `/img/t/${t}/${n}` : null;
export function srcCartel(c, t = 'w342') {
  if (c.poster) return c.poster.startsWith('u-') ? `/img/u/${c.poster}` : `/img/t/${t}/${c.poster}`;
  return null;
}
export function srcFondo(c, t = 'w1280') { return c.backdrop ? `/img/t/${t}/${c.backdrop}` : c.shot ? `/img/f/${c.shot}` : null; }
export function img(src, alt, props) {
  const i = h('img', { alt: alt || '', loading: 'lazy', decoding: 'async', ...props });
  i.addEventListener('error', () => { i.classList.add('rota'); i.removeAttribute('alt'); }, { once: true });
  if (src) i.src = src; else i.classList.add('rota');
  return i;
}

export function equipo() {
  const u = navigator.userAgent, o = { kind: 'ordenador', model: 'Ordenador', os: '', app: '', screen: `${screen.width}x${screen.height}` };
  const v = r => (u.match(r) || [])[1]?.replace(/_/g, '.') || '';
  if (/iPhone/.test(u)) Object.assign(o, { kind: 'movil', model: 'iPhone', os: 'iOS ' + v(/OS ([\d_]+) like/) });
  else if (/iPad/.test(u) || (/Macintosh/.test(u) && navigator.maxTouchPoints > 1)) Object.assign(o, { kind: 'tablet', model: 'iPad', os: 'iPadOS ' + (v(/CPU OS ([\d_]+)/) || v(/Version\/([\d.]+)/)) });
  else if (/TV|Tizen|Web0S|webOS|BRAVIA|AFT/.test(u)) Object.assign(o, { kind: 'tele', model: 'Televisor', os: /Tizen/.test(u) ? 'Tizen' : /Web0S|webOS/.test(u) ? 'webOS' : 'Android TV' });
  else if (/Quest/.test(u)) Object.assign(o, { kind: 'gafas', model: v(/(Quest[^;)]*)/) || 'Gafas VR', os: 'Android' });
  else if (/Android/.test(u)) { const m = v(/Android [^;]+; ([^;)]+?)(?: Build|\))/); Object.assign(o, { kind: /Mobile/.test(u) ? 'movil' : 'tablet', model: m && m !== 'K' ? m : /Mobile/.test(u) ? 'Móvil Android' : 'Tablet Android', os: 'Android ' + v(/Android ([\d.]+)/) }); }
  else if (/Windows/.test(u)) Object.assign(o, { model: 'PC con Windows', os: 'Windows' });
  else if (/Macintosh/.test(u)) Object.assign(o, { model: 'Mac', os: 'macOS' });
  else if (/CrOS/.test(u)) Object.assign(o, { model: 'Chromebook', os: 'ChromeOS' });
  else if (/Linux/.test(u)) Object.assign(o, { model: 'PC con Linux', os: 'Linux' });
  o.app = /Edg\//.test(u) ? 'Edge' : /OPR\//.test(u) ? 'Opera' : /SamsungBrowser/.test(u) ? 'Samsung Internet' : /Vivaldi/.test(u) ? 'Vivaldi' : /Firefox|FxiOS/.test(u) ? 'Firefox' : /Chrome|CriOS/.test(u) ? 'Chrome' : /Safari/.test(u) ? 'Safari' : 'Navegador';
  if (instalada()) o.app = 'App instalada';
  return o;
}
export async function equipoFino() {
  const o = equipo();
  try {
    const x = await navigator.userAgentData?.getHighEntropyValues?.(['model', 'platformVersion', 'platform']);
    if (x?.model) o.model = x.model;
    if (x?.platform === 'Android' && x.platformVersion) o.os = 'Android ' + x.platformVersion.split('.')[0];
    if (x?.platform === 'Windows') o.os = parseInt(x.platformVersion) >= 13 ? 'Windows 11' : 'Windows 10';
  } catch { }
  return o;
}
// Android avisa cuando la app se puede instalar; se guarda para ofrecerlo con un botón.
export const inst = { ev: null };
addEventListener('beforeinstallprompt', e => { e.preventDefault(); inst.ev = e; dispatchEvent(new Event('instalable')); });
addEventListener('appinstalled', () => { inst.ev = null; });
export const instalada = () => matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;
export const esApple = () => /iPhone|iPad/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

export async function copiar(t) {
  try { await navigator.clipboard.writeText(t); }
  catch {
    const a = h('textarea', { style: { position: 'fixed', opacity: 0 } }); a.value = t;
    (document.querySelector('dialog[open]') || document.body).append(a); a.select(); document.execCommand('copy'); a.remove();
  }
  aviso('Copiado');
}
