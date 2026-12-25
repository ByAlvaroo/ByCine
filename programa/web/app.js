import { S, h, vaciar, icono, api, aviso, intenta, ventana, norma, duracion, reloj, peso, plural, idioma, resol, guarda, lee, foto, srcCartel, srcFondo, img, equipoFino, instalada, esApple, inst } from './nucleo.js';
import { reproducir, cerrarRepro } from './reproductor.js';
import * as A from './admin.js';

const app = document.getElementById('app');
let zona, buscadorTxt = '', alturas = new Map(), claveVista = '0', limpiar = null;
export let ficha = id => S.cat?.find(c => c.id === id);

// ---------- Arranque y sesión ----------

async function arranca() {
  const lento = setTimeout(() => { if (!app.childElementCount) vaciar(app, h('main.puerta', null, h('div.taquilla', null, h('h1', null, marca()), h('p', { role: 'status' }, 'Cargando…')))); }, 700);
  try { await abre(); } catch (e) { roto(e); } finally { clearTimeout(lento); }
}
function roto(e) {
  console.error(e);
  puerta(h('p.grande', null, 'Algo ha fallado al abrir'), h('p', null, 'Vuelve a cargar la página. Si sigue igual, manda esto al administrador:'), h('p.ruta', null, `${e?.message || e} (${S.boot?.version || ''})`),
    h('button.boton.principal', { onclick: () => location.reload() }, 'Volver a cargar'));
}
async function abre() {
  try { S.boot = await api('/api/boot'); } catch (e) { return sinConexion(); }
  document.title = S.boot.name;
  if (location.pathname === '/entrar') { if (location.hash.length > 20) return invitacion(location.hash.slice(1)); history.replaceState(null, '', '/'); }
  if (S.boot.setup) return S.boot.local ? primeraVez() : puerta(h('p', null, `${S.boot.name} todavía no está listo. El administrador tiene que crear su cuenta en el ordenador.`));
  try { S.me = await api('/api/me'); }
  catch (e) {
    if (e.code === 'red') return sinConexion();
    if (['login', 'pending', 'paused', 'expired', 'blocked'].includes(e.code)) return; // ya se ha mostrado qué pasa
    throw e;
  }
  await entra();
}
async function entra() {
  try { await catalogo(); } catch (e) { if (e.code === 'red') return sinConexion(); throw e; }
  marco();
  await pinta();
}
export async function catalogo() {
  const r = await api('/api/catalog');
  S.cat = r.titles; S.ver = r.ver; S.gente = null;
}
export async function refrescaYo() {
  const antes = S.ver;
  S.me = await api('/api/me');
  if (S.me.libVer !== antes) await catalogo();
  menus();
}

function sinConexion() {
  puerta(h('p.grande', null, 'El ordenador no responde'), h('p', null, 'Tiene que estar encendido y con el programa abierto. Si estás fuera de casa, comprueba también tu conexión.'),
    h('button.boton.principal', { onclick: () => location.reload() }, 'Volver a intentarlo'));
}

function marca() { return h('span.marca', null, S.boot?.name || S.me?.app || 'ByCine'); }
function puerta(...k) {
  limpiar?.(); limpiar = null;
  zona = null;
  vaciar(app, h('main.puerta', null, h('div.haz', { 'aria-hidden': 'true' }), h('div.taquilla', null, h('h1', null, marca()), ...k), h('p.firma', null, 'HECHO POR @BYALVARO__')));
}

function campo(etq, props, ayuda) { return h('label.campo', null, h('span', null, etq), h('input', props), ayuda && h('small', null, ayuda)); }
export { campo };

function primeraVez() {
  const n = campo('Tu nombre de usuario', { name: 'n', required: true, maxlength: 30, autocomplete: 'username', autocapitalize: 'none' });
  const p = campo('Contraseña', { name: 'p', type: 'password', required: true, minlength: 8, autocomplete: 'new-password' }, 'Ocho caracteres o más. Con ella se controla todo, así que no la compartas.');
  const q = campo('Repite la contraseña', { name: 'q', type: 'password', required: true, autocomplete: 'new-password' });
  const err = h('p.error', { role: 'alert' });
  puerta(h('p.grande', null, 'Crea tu cuenta de administrador'), h('form', {
    onsubmit: async e => {
      e.preventDefault(); const f = e.target;
      if (f.p.value !== f.q.value) return void (err.textContent = 'Las contraseñas no coinciden.');
      try {
        await api('/api/setup', { name: f.n.value, pass: f.p.value });
        await api('/api/login', { name: f.n.value, pass: f.p.value, device: await equipoFino() });
        location.replace('/');
      } catch (x) { err.textContent = x.message; }
    }
  }, n, p, q, err, h('button.boton.principal', null, 'Crear cuenta')));
}

function entrada(msg) {
  const err = h('p.error', { role: 'alert' }, msg || '');
  const bot = h('button.boton.principal', null, 'Entrar');
  puerta(h('form', {
    onsubmit: async e => {
      e.preventDefault(); const f = e.target; err.textContent = ''; bot.disabled = true;
      try { await api('/api/login', { name: f.n.value, pass: f.p.value, device: await equipoFino() }); location.reload(); }
      catch (x) { err.textContent = x.message; bot.disabled = false; }
    }
  }, campo('Usuario', { name: 'n', required: true, autocomplete: 'username', autocapitalize: 'none', autocorrect: 'off', spellcheck: 'false' }), campo('Contraseña', { name: 'p', type: 'password', required: true, autocomplete: 'current-password' }), err, bot),
    !instalada() && /Mobi|Android|iPhone|iPad|Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 0 && h('details.instalar', null, h('summary', null, 'Instálala antes de entrar'), instalar()));
}

async function invitacion(token) {
  let de;
  try { de = await api('/api/invite', { token }); }
  catch (e) { return e.code === 'red' ? sinConexion() : puerta(h('p.grande', null, 'No se puede usar este enlace'), h('p', null, e.message), h('a.boton', { href: '/', onclick: e => { e.preventDefault(); location.replace('/'); } }, 'Ya tengo cuenta')); }
  const err = h('p.error', { role: 'alert' }), b = h('button.boton.principal', null, 'Entrar');
  puerta(h('p.grande', null, `Hola, ${de.name}`), h('p', null, 'Elige tu contraseña y ya puedes entrar.'), h('form', {
    onsubmit: async e => {
      e.preventDefault(); const f = e.target; err.textContent = ''; b.disabled = true;
      try { await api('/api/invite', { token, pass: f.p.value, device: await equipoFino() }); history.replaceState(null, '', '/'); bienvenida(de.name); }
      catch (x) { err.textContent = x.message; b.disabled = false; }
    }
  }, h('input', { type: 'text', name: 'n', value: de.name, autocomplete: 'username', hidden: true, readonly: true }), campo('Tu contraseña', { name: 'p', type: 'password', required: true, minlength: de.min, autocomplete: 'new-password' }, `${de.min} caracteres o más. Apúntala: te la pedirá en cada aparato nuevo.`), err, b));
}
function bienvenida(nombre) {
  puerta(h('p.grande', null, 'Ya estás dentro'), h('p', null, 'Tu usuario es ', h('strong', null, nombre), '. Si quieres tenerla como una app más, instálala ahora.'), !instalada() && instalar(),
    h('button.boton', { onclick: () => location.replace('/') }, 'Empezar a ver'));
}
export function instalar() {
  const c = h('div.instala');
  const pon = () => vaciar(c, inst.ev ? h('button.boton.principal', { type: 'button', onclick: async () => { const e = inst.ev; inst.ev = null; await e.prompt(); const r = await e.userChoice.catch(() => ({})); vaciar(c, h('p', null, r.outcome === 'accepted' ? 'Instalada. Ya tienes el icono con tus otras apps.' : 'No se ha instalado. Puedes hacerlo cuando quieras desde Ajustes.')); } }, 'Instalar la app') : pasosInstalar());
  pon(); addEventListener('instalable', pon, { once: true });
  return c;
}
export function pasosInstalar() {
  return esApple()
    ? h('ol', null, h('li', null, 'Abre esta página en Safari.'), h('li', null, 'Pulsa el botón de compartir.'), h('li', null, 'Elige «Añadir a pantalla de inicio».'), h('li', null, 'Abre la app desde el icono e inicia sesión ahí.'))
    : h('ol', null, h('li', null, 'Abre esta página en Chrome.'), h('li', null, 'Pulsa el menú de los tres puntos.'), h('li', null, 'Elige «Instalar aplicación» o «Añadir a pantalla de inicio».'), h('li', null, 'Abre la app desde el icono e inicia sesión ahí.'),
      !isSecureContext && h('li', null, 'Con la dirección de la WiFi, Android solo crea un acceso directo. Para instalarla como app, entra con el enlace que empieza por https.'));
}

let esperando;
addEventListener('fuera', e => {
  const f = e.detail; clearInterval(esperando); cerrarRepro(true);
  document.querySelectorAll('dialog[open]').forEach(d => d.close());
  if (f.code === 'login') return entrada();
  const salir = h('button.boton', { onclick: async () => { await api('/api/logout', {}).catch(() => { }); location.replace('/'); } }, 'Entrar con otra cuenta');
  if (f.code === 'pending') {
    puerta(h('p.grande', null, 'Falta que te den paso'), h('p', null, 'El administrador tiene que aprobar este dispositivo. En cuanto lo haga, entrarás solo.'), salir);
    esperando = setInterval(async () => {
      const r = await fetch('/api/me', { headers: { 'X-ByCine': '1' } }).catch(() => null);
      if (r?.ok || r?.status === 401) location.reload();
    }, 4000);
  } else puerta(h('p.grande', null, f.message), salir);
});

// ---------- Marco: cabecera y navegación ----------

const SEC = [['/', 'Inicio', 'inicio'], ['/peliculas', 'Películas', 'cine'], ['/series', 'Series', 'series'], ['/buscar', 'Buscar', 'buscar'], ['/ajustes', 'Ajustes', 'ajustes']];
let navs = [];
function marco() {
  zona = h('main', { id: 'zona', tabindex: '-1' });
  const enlace = ([r, t, i], abajo) => h('a', { href: r, 'data-r': r }, abajo && icono(i), h('span', null, t), r === '/ajustes' && h('b.globo'));
  const arriba = h('header.cabeza', null, h('a.logo', { href: '/' }, marca()), h('nav', { 'aria-label': 'Principal' }, SEC.map(x => enlace(x))));
  const abajo = h('nav.pie', { 'aria-label': 'Principal' }, SEC.map(x => enlace(x, true)));
  navs = [arriba, abajo];
  vaciar(app, arriba, zona, abajo);
  menus();
}
function menus() {
  const p = location.pathname, act = p === '/' ? '/' : '/' + p.split('/')[1];
  for (const n of navs) {
    n.querySelectorAll('a[data-r]').forEach(a => { a.dataset.r === act ? a.setAttribute('aria-current', 'page') : a.removeAttribute('aria-current'); });
    n.querySelectorAll('.globo').forEach(g => { const k = S.me?.pending || 0; g.textContent = k || ''; g.hidden = !k; g.title = k ? 'Dispositivos esperando permiso' : ''; });
  }
}

// ---------- Rutas ----------

export function ir(ruta, cambia) {
  alturas.set(claveVista, scrollY);
  if (cambia) history.replaceState({ k: claveVista }, '', ruta);
  else history.pushState({ k: claveVista = String(Date.now()) }, '', ruta);
  pinta();
}
document.addEventListener('click', e => {
  const a = e.target.closest('a[href^="/"]');
  if (!a || e.defaultPrevented || e.ctrlKey || e.metaKey || e.shiftKey || e.button || a.target) return;
  e.preventDefault();
  a.closest('dialog')?.close();
  if (a.getAttribute('href') !== location.pathname + location.search) ir(a.getAttribute('href')); else scrollTo({ top: 0, behavior: 'smooth' });
});
addEventListener('popstate', e => {
  alturas.set(claveVista, scrollY);
  claveVista = e.state?.k || '0';
  if (cerrarRepro()) return;
  if (S.me) pinta(alturas.get(claveVista) || 0);
});
if ('scrollRestoration' in history) history.scrollRestoration = 'manual';

let turno = 0;
export async function pinta(y = 0) {
  if (!zona) return;
  const mio = ++turno, p = location.pathname.split('/').filter(Boolean).map(decodeURIComponent);
  limpiar?.(); limpiar = null;
  menus();
  try {
    const vista = { '': inicio, peliculas: () => rejilla('movie'), series: () => rejilla('show'), videos: () => rejilla('video'), lista: miLista, buscar, t: () => titulo(p[1]), p: () => persona(p[1]), ajustes: () => A.ajustes(p) }[p[0] || ''];
    if (!vista) return ir('/', true);
    const r = await vista();
    if (mio !== turno) return;
    limpiar = r.limpiar || null;
    vaciar(zona, r.nodo || r);
    zona.dataset.vista = p[0] || 'inicio';
    scrollTo(0, y);
    r.lista?.();
  } catch (e) {
    if (mio !== turno || !zona) return;
    if (e.code === 'red') return sinConexion();
    vaciar(zona, h('section.vacio', null, h('h1', null, 'No está aquí'), h('p', null, e.message), h('a.boton.principal', { href: '/' }, 'Volver al inicio')));
  }
}

// ---------- Piezas ----------

export function cartel(c, extra) {
  const src = srcCartel(c);
  const tono = [...c.name].reduce((a, x) => a * 31 + x.charCodeAt(0) >>> 0, 7) % 5;
  return h('span.cartel', { class: `tono${tono}${src ? '' : ' sin'}` },
    src ? img(src, '') : c.shot && img(`/img/f/${c.shot}`, ''),
    h('span.rotulo', { 'aria-hidden': 'true' }, c.name),
    extra);
}
export function tarjeta(c, sub) {
  const visto = c.seen === 1;
  return h('a.tarjeta', { href: `/t/${c.id}` }, cartel(c, visto && h('span.visto', { title: 'Vista' }, icono('ok'))),
    h('span.nom', null, c.name), h('span.sub', null, sub ?? (c.kind === 'show' ? plural(c.seasons, 'temporada', 'temporadas') : c.year || (c.kind === 'video' ? duracion(c.minutes) : ''))));
}
function fila(tit, nodos, ruta, clase) {
  if (!nodos.length) return null;
  const cinta = h('div.cinta', { class: clase || '' }, nodos);
  const mueve = d => cinta.scrollBy({ left: d * cinta.clientWidth * .85, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
  const a = h('button.redondo', { 'aria-label': 'Anteriores', onclick: () => mueve(-1) }, icono('atras')), b = h('button.redondo', { 'aria-label': 'Siguientes', onclick: () => mueve(1) }, icono('sig'));
  const mira = () => { a.disabled = cinta.scrollLeft < 8; b.disabled = cinta.scrollLeft + cinta.clientWidth > cinta.scrollWidth - 8; flechas.hidden = cinta.scrollWidth <= cinta.clientWidth + 8; };
  const flechas = h('span.flechas', null, a, b);
  cinta.addEventListener('scroll', mira, { passive: true });
  new ResizeObserver(mira).observe(cinta);
  return h('section.fila', null, h('header', null, h('h2', null, ruta ? h('a', { href: ruta }, tit, icono('sig')) : tit), flechas), cinta);
}
const recientes = l => [...l].sort((a, b) => b.added - a.added);
function portada(c, etq, pie, botones) {
  const f = srcFondo(c);
  return h('section.portada', null, h('div.fondo', { 'aria-hidden': 'true' }, f && img(f, '', { loading: 'eager', fetchpriority: 'high' })),
    h('div.dentro', null, etq && h('p.antes', null, etq), h('h1.titular', { class: talla(c.name) }, h('a', { href: `/t/${c.id}` }, c.name)), pie, h('div.botones', null, botones)));
}
const talla = n => n.length > 34 ? 'xl' : n.length > 20 ? 'l' : '';
export function barra(pos, dur) { return h('span.avance', { 'aria-hidden': 'true' }, h('i', { style: { width: Math.min(100, pos / dur * 100) + '%' } })); }

// ---------- Inicio ----------

async function inicio() {
  if (!S.cat.length) return S.me.admin ? A.bienvenida() : h('section.vacio', null, h('h1', null, 'Aún no hay nada que ver'), h('p', null, 'Cuando el administrador añada películas o series, aparecerán aquí.'));
  const r = await api('/api/home');
  const c = S.cat, sigue = r.resume;
  let arriba, resto = sigue;
  const conFondo = recientes(c.filter(x => x.kind !== 'video' && (x.backdrop || x.shot) && x.seen !== 1));
  if (sigue.length) {
    const s = sigue[0]; resto = sigue.slice(1);
    arriba = portada(s.title, s.pos > 0 ? 'Sigue donde lo dejaste' : 'Te toca el siguiente', h('div.datos', null, s.label && h('p', null, s.label), s.pos > 0 && h('p.queda', null, barra(s.pos, s.dur), `Quedan ${duracion(Math.round((s.dur - s.pos) / 60))}`)),
      [h('button.boton.principal', { onclick: () => reproducir(s.file) }, icono('play'), s.pos > 0 ? 'Continuar' : 'Ver capítulo'), h('a.boton', { href: `/t/${s.title.id}` }, 'Ver ficha')]);
  } else if (conFondo.length) {
    const s = conFondo.find(x => x.backdrop) || conFondo[0];
    arriba = portada(s, 'Recién añadida', h('p.datos', null, [s.year, s.genres?.slice(0, 2).map((g, i) => i ? g.toLowerCase() : g).join(' y '), s.kind === 'show' ? plural(s.seasons, 'temporada', 'temporadas') : duracion(s.minutes)].filter(Boolean).join(', ')),
      [h('a.boton.principal', { href: `/t/${s.id}` }, 'Ver ficha')]);
  }
  const pelis = c.filter(x => x.kind === 'movie' && x.res), series = c.filter(x => x.kind === 'show'), videos = c.filter(x => x.kind === 'video');
  const generos = {};
  for (const x of [...pelis, ...series]) for (const g of x.genres || []) (generos[g] ??= []).push(x);
  const gs = Object.entries(generos).filter(([, l]) => l.length >= 4).sort((a, b) => b[1].length - a[1].length).slice(0, 8);
  const pendiente = S.me.admin && await A.pasosPendientes();
  return h('div.inicio', null, arriba, pendiente,
    fila('Seguir viendo', resto.map(s => h('button.escena', { onclick: () => reproducir(s.file) },
      h('span.foto', null, img(s.still ? foto(s.still, 'w500') : srcFondo(s.title, 'w780') || `/img/f/${s.file}`, ''), h('span.pulsa', null, icono('play')), s.pos > 0 && barra(s.pos, s.dur)), h('span.nom', null, s.title.name), h('span.sub', null, s.label || `Quedan ${duracion(Math.round((s.dur - s.pos) / 60))}`))), null, 'anchas'),
    fila('Mi lista', r.list.map(ficha).filter(Boolean).slice(0, 20).map(x => tarjeta(x)), '/lista'),
    fila('Lo último en llegar', recientes([...pelis, ...series]).slice(0, 20).map(x => tarjeta(x))),
    fila('Series', recientes(series).slice(0, 20).map(x => tarjeta(x)), '/series'),
    gs.map(([g, l]) => fila(g, l.sort((a, b) => (b.rating || 0) - (a.rating || 0)).slice(0, 20).map(x => tarjeta(x)), `/peliculas?genero=${encodeURIComponent(g)}`)),
    fila('Vídeos', recientes(videos).slice(0, 20).map(x => tarjeta(x)), '/videos'));
}

// ---------- Rejillas ----------

const ORD = { nombre: ['Por título', (a, b) => norma(a.name) < norma(b.name) ? -1 : 1], nuevas: ['Últimas añadidas', (a, b) => b.added - a.added], ano: ['Año', (a, b) => (b.year || 0) - (a.year || 0)], nota: ['Mejor nota', (a, b) => (b.rating || 0) - (a.rating || 0)] };
function rejilla(tipo) {
  const q = new URLSearchParams(location.search);
  let gen = q.get('genero') || '', ord = q.get('orden') || (tipo === 'video' ? 'nuevas' : lee('orden') || 'nombre'), ver = q.get('ver') || '';
  if (!ORD[ord]) ord = 'nombre';
  const deTipo = S.cat.filter(c => c.kind === tipo);
  const todos = gen && tipo === 'movie' && !deTipo.some(c => c.genres?.includes(gen)) ? S.cat.filter(c => c.kind !== 'video') : deTipo;
  const nombre = { movie: 'Películas', show: 'Series', video: 'Vídeos' }[tipo];
  if (!deTipo.length) return h('section.vacio', null, h('h1', null, nombre), h('p', null, S.me.admin ? 'Todavía no hay nada aquí. Añade una carpeta y aparecerá solo.' : 'Todavía no hay nada aquí.'), S.me.admin && h('a.boton.principal', { href: '/ajustes/biblioteca' }, 'Añadir carpeta'));
  const cuenta = {};
  todos.forEach(c => (c.genres || []).forEach(g => cuenta[g] = (cuenta[g] || 0) + 1));
  const chips = h('div.chips', { role: 'group', 'aria-label': tipo === 'video' ? 'Carpetas' : 'Géneros' }), malla = h('div.malla'), total = h('span.total');
  const pon = () => {
    let l = todos.filter(c => (!gen || c.genres?.includes(gen)) && (ver !== 'pendientes' || c.seen !== 1)).sort(ORD[ord][1]);
    total.textContent = l.length;
    vaciar(malla, l.length ? l.map(c => tarjeta(c)) : h('p.nada', null, 'Nada con ese filtro.'));
    chips.querySelectorAll('button').forEach(b => b.setAttribute('aria-pressed', b.dataset.g === gen));
    const u = new URLSearchParams(); if (gen) u.set('genero', gen); if (ord !== 'nombre') u.set('orden', ord); if (ver) u.set('ver', ver);
    history.replaceState(history.state, '', location.pathname + (String(u) ? '?' + u : ''));
  };
  vaciar(chips, [['', 'Todo'], ...Object.keys(cuenta).sort((a, b) => a.localeCompare(b, 'es')).map(g => [g, g])].map(([g, t]) => h('button.chip', { 'data-g': g, onclick: () => { gen = g; pon(); } }, t)));
  const sel = h('select', { 'aria-label': 'Ordenar', onchange: e => { ord = e.target.value; if (tipo !== 'video') guarda('orden', ord); pon(); } }, Object.entries(ORD).map(([k, [t]]) => h('option', { value: k, selected: k === ord }, t)));
  const pen = h('label.marca-ver', null, h('input', { type: 'checkbox', checked: !!ver, onchange: e => { ver = e.target.checked ? 'pendientes' : ''; pon(); } }), 'Sin ver');
  const nodo = h('div.pagina', null, h('header.cab', null, h('h1', null, nombre, total), h('div.filtros', null, pen, sel)), chips, malla);
  pon();
  return { nodo, lista: () => chips.querySelector('[aria-pressed=true]')?.scrollIntoView({ inline: 'center', block: 'nearest' }) };
}

async function miLista() {
  const r = await api('/api/home'), l = r.list.map(ficha).filter(Boolean);
  return h('div.pagina', null, h('header.cab', null, h('h1', null, 'Mi lista', h('span.total', null, l.length))), l.length ? h('div.malla', null, l.map(c => tarjeta(c))) : h('p.nada', null, 'Pulsa «Mi lista» en la ficha de una película o serie para guardarla aquí.'));
}

// ---------- Buscar ----------

async function buscar() {
  S.gente ??= await api('/api/people');
  const caja = h('input', { type: 'search', placeholder: 'Título, actor, directora…', 'aria-label': 'Buscar', value: buscadorTxt = new URLSearchParams(location.search).get('q') ?? '', enterkeyhint: 'search', autocomplete: 'off' });
  const sale = h('div.salida');
  const busca = () => {
    const t = norma(caja.value); buscadorTxt = caja.value;
    history.replaceState(history.state, '', '/buscar' + (caja.value ? '?q=' + encodeURIComponent(caja.value) : ''));
    if (!t) return vaciar(sale, fila('Quién sale más en tu videoteca', S.gente.filter(p => p.photo || p.n > 1).slice(0, 30).map(cara)), h('nav.atajos', null, [['/peliculas', 'Películas'], ['/series', 'Series'], ['/videos', 'Vídeos'], ['/lista', 'Mi lista']].filter(x => x[0] !== '/videos' || S.cat.some(c => c.kind === 'video')).map(([r, n]) => h('a', { href: r }, n))));
    const pal = t.split(' '), va = s => { const n = ' ' + norma(s); return pal.every(p => n.includes(' ' + p)); };
    const tit = S.cat.filter(c => va(c.name) || c.original && va(c.original) || String(c.year) === t).sort((a, b) => norma(b.name).startsWith(t) - norma(a.name).startsWith(t));
    const gen = S.cat.filter(c => !tit.includes(c) && c.genres?.some(g => va(g)));
    const per = S.gente.filter(p => va(p.name)).slice(0, 24);
    vaciar(sale, tit.length > 0 && h('section', null, h('h2', null, 'Títulos'), h('div.malla', null, tit.slice(0, 60).map(c => tarjeta(c)))),
      fila('Personas', per.map(cara)), gen.length > 0 && h('section', null, h('h2', null, 'Del mismo género'), h('div.malla', null, gen.slice(0, 40).map(c => tarjeta(c)))),
      !tit.length && !per.length && !gen.length && h('p.nada', null, `No hay nada que coincida con «${caja.value.trim()}».`));
  };
  caja.addEventListener('input', busca);
  busca();
  return { nodo: h('div.pagina.busca', null, h('div.cajon', null, icono('buscar'), caja), sale), lista: () => { if (!caja.value && matchMedia('(pointer: fine)').matches) caja.focus(); } };
}
function cara(p) {
  return h('a.cara', { href: `/p/${encodeURIComponent(p.id)}` }, h('span.retrato', null, p.photo ? img(foto(p.photo), '') : h('span.letra', { 'aria-hidden': 'true' }, p.name[0])),
    h('span.nom', null, p.name), h('span.sub', null, p.role || p.job || (p.n ? plural(p.n, 'título', 'títulos') : '')));
}

// ---------- Ficha ----------

async function titulo(id) {
  const t = await api(`/api/title/${id}`), c = t.card;
  const fondo = srcFondo(c), serie = c.kind === 'show', f0 = t.files[0], sig = t.next;
  const toca = sig ? t.files.find(f => f.file === sig.file) : f0;
  const repon = async () => { await refrescaYo().catch(() => { }); pinta(scrollY); };

  let enLista = c.listed;
  const bLista = h('button.boton', { 'aria-pressed': String(!!enLista), onclick: intenta(async () => { await api('/api/list', { id: c.id, on: !enLista }); enLista = !enLista; const k = ficha(c.id); if (k) k.listed = enLista; bLista.setAttribute('aria-pressed', enLista); vaciar(bLista, icono(enLista ? 'ok' : 'mas'), 'Mi lista'); }) }, icono(enLista ? 'ok' : 'mas'), 'Mi lista');
  const vista = c.seen === 1;
  const bVista = h('button.boton', { 'aria-pressed': String(vista), onclick: intenta(async () => { await api('/api/seen', { title: c.id, on: !vista }); await catalogo(); pinta(scrollY); }) }, icono('ojo'), vista ? 'Vista' : 'Marcar como vista');
  const malo = toca.bad || toca.missing;
  const bVer = h('button.boton.principal.gordo', { disabled: !!malo, onclick: () => reproducir(toca.file) }, icono('play'), sig?.pos > 0 ? `Continuar${serie ? ` T${toca.season} E${toca.episode}` : ''}` : serie ? `Ver T${toca.season} E${toca.episode}` : c.kind === 'video' ? 'Ver vídeo' : 'Ver película');

  const datos = [c.year, serie ? plural(c.seasons, 'temporada', 'temporadas') : duracion(t.runtime || c.minutes), ...(c.genres || [])].filter(Boolean);
  const uno = (rol, max = 4) => (t.crew || []).filter(p => p.role?.toLowerCase().includes(rol)).slice(0, max);
  const nombres = l => l.map((p, i) => [i ? ' ' : '', h('a', { href: `/p/${encodeURIComponent(p.id)}` }, p.name)]);
  const linea = (pre, [a, ...l]) => a ? [h('span', null, h('small', null, pre), ' ', nombres([a])), ' ', nombres(l), ' '] : null;
  const creditos = (t.cast?.length || t.crew?.length) ? h('p.creditos', null, linea('dirigida por', uno('dirección', 3)), linea('creada por', uno('creación', 3)), linea('con', (t.cast || []).slice(0, 9)), linea('guion de', uno('guion', 3)), linea('música de', uno('música', 2)), linea('fotografía de', uno('fotografía', 1))) : null;

  let cuerpo;
  if (serie) cuerpo = capitulos(t, toca, repon);
  else if (t.files.length > 1) cuerpo = h('section.bloque', null, h('h2', null, 'Versiones'), h('div.versiones', null, t.files.map(f => h('button.version', { disabled: !!(f.bad || f.missing), onclick: () => reproducir(f.file) }, icono('play'), h('span', null, f.bad ? 'No se puede leer' : [resol(f.res) + (f.hdr ? ' HDR' : ''), audios(f), peso(f.size), f.where].filter(Boolean).join(', '))))));

  const filaDet = (k, v) => v && h('div', null, h('dt', null, k), h('dd', null, v));
  const lis = l => [...new Set(l.filter(Boolean))].join(', ');
  return h('article.ficha', null,
    h('section.portada.baja', null, h('div.fondo', { 'aria-hidden': 'true' }, fondo && img(fondo, '', { loading: 'eager' })),
      h('div.dentro', null, h('div.cartelon', null, cartel(c)), h('div.info', null,
        h('h1.titular', { class: talla(c.name) }, c.name), t.tagline && h('p.lema', null, t.tagline),
        h('ul.datos', null, c.age >= 0 && h('li.edad', { class: 'e' + (c.age >= 18 ? 18 : c.age >= 16 ? 16 : c.age >= 12 ? 12 : c.age >= 7 ? 7 : 0), title: c.age ? `Para mayores de ${c.age} años` : 'Para todos los públicos' }, c.age ? c.age : 'TP'), datos.map(d => h('li', null, d)), c.rating > 0 && h('li.nota', { title: 'Nota media en TMDB' }, c.rating.toFixed(1).replace('.', ','))),
        malo && h('p.error', null, toca.missing ? toca.why : `Este archivo no se puede reproducir: ${toca.bad}`),
        h('div.botones', null, bVer, bLista, bVista, S.me.admin && h('button.boton', { onclick: () => A.editar(t, repon) }, icono('editar'), 'Editar ficha')),
        sig?.pos > 0 && h('p.queda', null, barra(sig.pos, toca.dur), `Quedan ${duracion(Math.round((toca.dur - sig.pos) / 60))}`),
        t.overview ? h('p.sinopsis', null, t.overview) : S.me.admin && c.kind !== 'video' && h('p.sinopsis.suave', null, 'Sin sinopsis. Búscala o escríbela tú desde «Editar ficha».')))),
    creditos, cuerpo,
    fila('Reparto', (t.cast || []).map(cara)),
    fila('Detrás de las cámaras', (t.crew || []).map(cara)),
    fila('Parecidas en tu videoteca', t.like.map(ficha).filter(Boolean).map(x => tarjeta(x))),
    h('section.bloque', null, h('h2', null, 'Detalles'), h('dl.detalles', null,
      filaDet('Título original', c.original), filaDet('País', (t.country || []).join(', ')), filaDet('Calidad', lis(t.files.map(f => f.bad ? '' : resol(f.res) + (f.hdr ? ' HDR' : '')))),
      filaDet('Audio', lis(t.files.flatMap(f => (f.audio || []).map(a => a.lang && idioma(a.lang))))), filaDet('Subtítulos', lis(t.files.flatMap(f => f.subs.map(s => idioma(s.lang))))), filaDet('Ocupa', peso(t.files.reduce((a, f) => a + f.size, 0))),
      S.me.admin && !serie && t.files.map(f => filaDet('Archivo', [h('span.ruta', null, f.path), f.how && h('small', null, f.how)])))));
}
const audios = f => [...new Set((f.audio || []).map(a => idioma(a.lang)))].join(' y ') || 'sin sonido';

function capitulos(t, toca, repon) {
  const ts = [...new Set(t.files.map(f => f.season))];
  let act = toca.season;
  const lista = h('ol.capitulos'), chips = h('div.chips', { role: 'group', 'aria-label': 'Temporadas' }), nota = h('p.suave.nota-temp');
  const pon = () => {
    chips.querySelectorAll('button').forEach(b => b.setAttribute('aria-pressed', +b.dataset.t === act));
    const de = t.files.filter((f, i, l) => f.season === act && l.findIndex(x => x.season === f.season && x.episode === f.episode) === i);
    nota.textContent = t.seasons?.[act]?.overview || ''; nota.hidden = !nota.textContent;
    const todo = de.every(f => f.done);
    vaciar(marcar, icono('ojo'), todo ? 'Quitar marca de vista' : 'Marcar temporada como vista');
    marcar.onclick = intenta(async () => { await api('/api/seen', { title: t.card.id, season: act, on: !todo }); await catalogo(); repon(); });
    vaciar(lista, de.map(f => h('li', { class: f.done ? 'hecho' : '' }, h('button.capitulo', { title: f.path, disabled: !!(f.bad || f.missing), onclick: () => reproducir(f.file) },
      h('span.foto', null, img(f.still ? foto(f.still, 'w500') : `/img/f/${f.file}`, ''), h('span.pulsa', null, icono('play')), f.done && h('span.visto', { title: 'Visto' }, icono('ok')), f.pos > 0 && barra(f.pos, f.dur)),
      h('span.txt', null, h('strong', null, `${f.episode}${f.epEnd ? ' y ' + f.epEnd : ''}. ${f.name || 'Capítulo ' + f.episode}`), h('span.sub', null, f.bad ? 'No se puede leer: ' + f.bad : f.missing ? f.why : duracion(Math.round(f.dur / 60))), f.text && h('span.que', null, f.text))))));
  };
  const marcar = h('button.boton.fino');
  vaciar(chips, ts.map(n => h('button.chip', { 'data-t': n, onclick: () => { act = n; pon(); } }, n === 0 ? 'Especiales' : `Temporada ${n}`)));
  pon();
  return h('section.bloque', null, h('header.cab2', null, h('h2', null, 'Capítulos'), marcar), ts.length > 1 && chips, nota, lista);
}

// ---------- Persona ----------

async function persona(id) {
  const p = await api(`/api/person/${encodeURIComponent(id)}`);
  const fecha = f => new Date(f + 'T12:00').toLocaleDateString('es-ES', { day: 'numeric', month: 'long', year: 'numeric' });
  const anos = (a, b) => { const x = new Date(a), y = b ? new Date(b) : new Date(); return y.getFullYear() - x.getFullYear() - (y.getMonth() < x.getMonth() || y.getMonth() === x.getMonth() && y.getDate() < x.getDate() ? 1 : 0); };
  const aqui = p.here.map(x => ({ c: ficha(x.id), r: x.role })).filter(x => x.c).sort((a, b) => (b.c.year || 0) - (a.c.year || 0));
  const bio = p.bio && h('p.bio', null, p.bio), mas = p.bio?.length > 420 && h('button.enlace', { onclick: () => { bio.classList.toggle('abierta'); mas.textContent = bio.classList.contains('abierta') ? 'Leer menos' : 'Leer más'; } }, 'Leer más');
  const films = p.films || [], hueco = h('ol.filmo');
  const pon = n => vaciar(hueco, films.slice(0, n).map(f => h('li', null, h('span.ano', null, f.year || 'Sin fecha'), h('span', null, f.name, f.kind === 'show' && h('small', null, ' serie')), h('span.sub', null, f.role))), films.length > n && h('li.todas', null, h('button.boton', { onclick: () => pon(999) }, `Ver las ${films.length}`)));
  pon(25);
  return h('article.persona', null, h('header', null, h('span.retrato', null, p.photo ? img(foto(p.photo, 'h632'), '') : h('span.letra', { 'aria-hidden': 'true' }, p.name[0])),
    h('div', null, h('h1.titular', { class: talla(p.name) }, p.name), p.birthday && h('p.suave', null, `Nació el ${fecha(p.birthday)}${p.place ? ' en ' + p.place : ''}. ${p.deathday ? `Murió el ${fecha(p.deathday)}, con ${anos(p.birthday, p.deathday)} años.` : `Tiene ${anos(p.birthday)} años.`}`), bio, mas)),
    h('section.bloque', null, h('h2', null, 'En tu videoteca'), h('div.malla', null, aqui.map(x => tarjeta(x.c, x.r)))),
    films.length > 0 && h('section.bloque', null, h('h2', null, 'El resto de su filmografía'), hueco));
}

// ---------- Arranca ----------

if ('serviceWorker' in navigator && isSecureContext) navigator.serviceWorker.register('/sw.js').catch(() => { });
addEventListener('visibilitychange', () => { if (!document.hidden && S.me && zona && !document.querySelector('.repro')) refrescaYo().catch(() => { }); });
setInterval(() => { if (!document.hidden && S.me?.admin && zona && !document.querySelector('.repro')) refrescaYo().catch(() => { }); }, 20000);
export const alSalirDelVideo = async () => { try { await catalogo(); S.me = await api('/api/me'); } catch { } pinta(scrollY); };
arranca();
