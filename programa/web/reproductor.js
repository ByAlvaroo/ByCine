// Reproductor: vídeo directo o por trozos, subtítulos propios, audio, calidad y capítulo siguiente.
import { S, h, vaciar, icono, api, aviso, idioma, reloj, guarda, lee, foto, srcCartel, img } from './nucleo.js';
import { alSalirDelVideo } from './app.js';

let R = null;
const lista = f => new Promise((ok, no) => { if (window.Hls) return ok(); const s = h('script', { src: '/hls.min.js', onload: ok, onerror: no }); document.head.append(s); });
const caps = (() => { const v = document.createElement('video'); return { hevc: !!v.canPlayType('video/mp4; codecs="hvc1.1.6.L120.90"'), av1: !!v.canPlayType('video/mp4; codecs="av01.0.05M.08"'), vp9: !!v.canPlayType('video/webm; codecs="vp9"') }; })();

export async function reproducir(archivo, op = {}) {
  if (!R) { monta(); history.pushState({ k: history.state?.k, video: true }, '', location.href); }
  await carga(archivo, op);
}

// Devuelve true si había un vídeo abierto y se ha cerrado.
export function cerrarRepro(sinVolver) {
  if (!R) return false;
  const r = R; R = null;
  manda(r, true);
  clearInterval(r.pulso); clearTimeout(r.oculta); r.hls?.destroy(); r.bloqueo?.release?.().catch(() => { });
  if (r.d) api(`/api/play/${r.d.id}/stop`, {}).catch(() => { });
  r.v.removeAttribute('src'); r.v.load();
  document.removeEventListener('keydown', teclas, true); document.removeEventListener('visibilitychange', visible);
  if (document.fullscreenElement) document.exitFullscreen().catch(() => { });
  r.caja.remove(); document.documentElement.classList.remove('viendo');
  if ('mediaSession' in navigator) navigator.mediaSession.metadata = null;
  if (!sinVolver) setTimeout(alSalirDelVideo, 250);
  return true;
}
const salir = () => history.back();

function monta() {
  const v = h('video', { playsinline: true, preload: 'auto', 'x-webkit-airplay': 'allow' });
  const r = R = { v, d: null, subs: [], sub: -1, desvio: 0, arrastra: false };
  const b = (n, t, f, c) => h('button.redondo', { 'aria-label': t, title: t, onclick: f, class: c || '' }, icono(n));
  r.titulo = h('div.rt'); r.letras = h('div.letras'); r.mensaje = h('div.rmsg', { role: 'status' }); r.gira = h('div.gira', { 'aria-label': 'Cargando' });
  r.bPlay = b('play', 'Reproducir', alterna, 'enorme');
  r.ahora = h('span', null, '0:00'); r.total = h('span', null, '0:00');
  r.linea = h('input.linea', { type: 'range', min: 0, max: 1000, step: 1, value: '0', 'aria-label': 'Posición' });
  r.burbuja = h('output.burbuja', { hidden: true });
  r.bSig = b('siguiente', 'Capítulo siguiente', () => r.d?.next && carga(r.d.next.file));
  r.bVoz = b('voz', 'Audio y subtítulos', menuVoz); r.bCal = h('button.calidad', { onclick: menuCalidad, 'aria-label': 'Calidad' });
  r.bPip = document.pictureInPictureEnabled || v.webkitSupportsPresentationMode?.('picture-in-picture') ? b('pip', 'Ver en ventana pequeña', pip) : null;
  r.bTele = b('tele', 'Enviar a la tele', () => v.webkitShowPlaybackTargetPicker?.()); r.bTele.hidden = true;
  v.addEventListener('webkitplaybacktargetavailabilitychanged', e => { r.bTele.hidden = e.availability !== 'available'; });
  r.bFull = b('completa', 'Pantalla completa', completa);
  if (!document.fullscreenEnabled && !v.webkitEnterFullscreen) r.bFull.hidden = true;
  r.proximo = h('div.proximo', { hidden: true });
  r.mandos = h('div.mandos', null,
    h('div.rarriba', null, b('atras', 'Volver', salir), r.titulo),
    h('div.rcentro', null, h('button.salto', { 'aria-label': 'Atrás 10 segundos', onclick: () => salta(-10) }, '−10'), r.bPlay, h('button.salto', { 'aria-label': 'Adelante 10 segundos', onclick: () => salta(10) }, '+10')),
    h('div.rabajo', null, h('div.rlinea', null, r.ahora, h('div.via', null, r.linea, r.burbuja), r.total), h('div.rbot', null, r.bVoz, r.bCal, h('span.hueco'), r.bSig, r.bTele, r.bPip, r.bFull)));
  r.caja = h('div.repro', { role: 'dialog', 'aria-label': 'Reproductor' }, v, r.letras, r.gira, r.mandos, r.proximo, r.mensaje);
  document.body.append(r.caja); document.documentElement.classList.add('viendo');

  v.addEventListener('play', () => { vaciar(r.bPlay, icono('pausa')); r.bPlay.setAttribute('aria-label', 'Pausa'); muestra(); despierta(); });
  v.addEventListener('pause', () => { vaciar(r.bPlay, icono('play')); r.bPlay.setAttribute('aria-label', 'Reproducir'); muestra(); manda(r); });
  for (const e of ['waiting', 'seeking', 'loadstart']) v.addEventListener(e, () => r.caja.classList.add('cargando'));
  for (const e of ['playing', 'canplay', 'seeked']) v.addEventListener(e, () => r.caja.classList.remove('cargando'));
  v.addEventListener('timeupdate', () => { pintaTiempo(); pintaLetras(); ofreceSiguiente(); });
  v.addEventListener('playing', () => { if (r.avisado !== r.d?.id) { r.avisado = r.d?.id; manda(r); } });
  v.addEventListener('ended', fin);
  v.addEventListener('error', () => { if (v.getAttribute('src') && !r.hls) reintenta(); });
  r.linea.addEventListener('input', () => { r.arrastra = true; const t = r.linea.value / 1000 * dur(); r.linea.style.setProperty('--v', r.linea.value / 10 + '%'); r.burbuja.hidden = false; r.burbuja.textContent = reloj(t); r.burbuja.style.left = r.linea.value / 10 + '%'; muestra(); });
  r.linea.addEventListener('change', () => { v.currentTime = r.linea.value / 1000 * dur(); r.arrastra = false; r.burbuja.hidden = true; r.linea.blur(); muestra(); });
  r.linea.addEventListener('pointercancel', () => { r.arrastra = false; r.burbuja.hidden = true; });
  let toque = 0;
  // Se escucha en toda la caja: con los mandos escondidos, el toque cae sobre el vídeo y no sobre ellos.
  r.caja.addEventListener('pointerup', e => {
    if (e.target.closest('button, input, a, .proximo, .rmsg')) return;
    const x = e.clientX / innerWidth, ya = Date.now();
    if (e.pointerType === 'mouse') { if (e.button) return; alterna(); if (ya - toque < 300) completa(); toque = ya; return; }
    if (ya - toque < 320 && (x < .35 || x > .65)) { salta(x < .5 ? -10 : 10); toque = 0; muestra(); return; }
    toque = ya;
    r.caja.classList.contains('quieto') ? muestra() : r.caja.classList.add('quieto');
  });
  // El navegador repite «movimientos» aunque el ratón esté quieto: solo cuentan los que cambian de sitio.
  r.caja.addEventListener('pointermove', e => {
    if (e.pointerType !== 'mouse' || Math.abs(e.clientX - (r.mx ?? -9)) + Math.abs(e.clientY - (r.my ?? -9)) < 3) return;
    r.mx = e.clientX; r.my = e.clientY; r.encima = !!e.target.closest?.('button, input, .proximo'); muestra(r.encima ? 2500 : 1300);
  });
  r.caja.addEventListener('pointerleave', e => { if (e.pointerType === 'mouse') muestra(400); });
  r.mandos.addEventListener('focusin', e => { if (e.target.matches(':focus-visible')) muestra(4000); });
  document.addEventListener('keydown', teclas, true); document.addEventListener('visibilitychange', visible);
  r.pulso = setInterval(() => manda(r), 10000);
}

async function carga(archivo, { audio = -1, calidad, desde, pausa } = {}) {
  const r = R; if (!r) return;
  const q = calidad ?? (lee('calidad') != null && lee('calidad') !== 'auto' ? +lee('calidad') : -1);
  r.caja.classList.add('cargando'); r.mensaje.replaceChildren(); r.proximo.hidden = true; r.noSig = false; r.finado = false;
  r.hls?.destroy(); r.hls = null; r.v.pause();
  const vuelta = r.vuelta = (r.vuelta || 0) + 1;
  let d;
  try { d = await api('/api/play', { file: archivo, audio, quality: q, caps }); }
  catch (e) { return falla(e.message); }
  if (R !== r || r.vuelta !== vuelta) return;
  const otro = r.d?.file !== archivo;
  if (otro) r.desvio = 0;
  r.d = d; d.file = archivo; r.errores = r.errores && !otro ? r.errores : 0;
  const pos = desde ?? (d.pos > 15 ? d.pos - 3 : 0);
  r.quiere = pos;
  vaciar(r.titulo, h('strong', null, d.title), d.label && h('span', null, d.label));
  r.bSig.hidden = !d.next; r.total.textContent = reloj(d.dur); r.bCal.textContent = etiqCal();
  r.bVoz.hidden = d.audio?.length < 2 && !d.subs.length;
  const v = r.v;
  if (d.mode === 'direct') { v.src = d.src; empieza(pos); }
  else if (v.webkitSetPresentationMode && v.canPlayType('application/vnd.apple.mpegurl')) { v.src = d.src; empieza(pos); }
  else {
    try { await lista(); } catch { return falla('No se ha podido cargar el reproductor.'); }
    if (R !== r || r.vuelta !== vuelta) return;
    if (!Hls.isSupported()) { v.src = d.src; empieza(pos); }
    else {
      const k = r.hls = new Hls({ startPosition: pos, maxBufferLength: 40, maxMaxBufferLength: 90, backBufferLength: 60, fragLoadPolicy: { default: { maxTimeToFirstByteMs: 65000, maxLoadTimeMs: 120000, timeoutRetry: { maxNumRetry: 2, retryDelayMs: 500, maxRetryDelayMs: 4000 }, errorRetry: { maxNumRetry: 4, retryDelayMs: 800, maxRetryDelayMs: 8000 } } } });
      let rec = 0;
      k.on(Hls.Events.ERROR, (_, e) => {
        if (!e.fatal) return;
        if (e.type === Hls.ErrorTypes.MEDIA_ERROR && rec++ < 2) return k.recoverMediaError();
        reintenta(e.response?.code === 410);
      });
      k.loadSource(d.src); k.attachMedia(v); empieza(null);
    }
  }
  if (!pausa) v.play().catch(() => { r.caja.classList.remove('cargando'); muestra(); });
  // Subtítulos: los elegidos antes o, si no, los forzados en el idioma del audio.
  const pref = d.subPref, idi = d.audio?.[d.audioIdx]?.lang;
  let s = otro ? -1 : r.sub;
  if (otro) {
    if (pref) s = d.subs.find(x => x.lang === pref && !x.forced)?.i ?? -1;
    if (s < 0) s = d.subs.find(x => x.forced && (x.lang === idi || x.lang === 'es'))?.i ?? -1;
  }
  ponSub(s);
  if ('mediaSession' in navigator) {
    const c = srcCartel({ poster: d.poster });
    navigator.mediaSession.metadata = new MediaMetadata({ title: d.label || d.title, artist: d.label ? d.title : '', artwork: c ? [{ src: c }] : [] });
    const pon = (a, f) => { try { navigator.mediaSession.setActionHandler(a, f); } catch { } };
    pon('play', () => v.play()); pon('pause', () => v.pause()); pon('seekbackward', () => salta(-10)); pon('seekforward', () => salta(10)); pon('nexttrack', d.next ? () => carga(d.next.file) : null);
  }
}
function empieza(pos) {
  const v = R.v;
  if (pos > 0) { const f = () => { v.currentTime = pos; }; v.readyState ? f() : v.addEventListener('loadedmetadata', f, { once: true }); }
}
const dur = () => R.d?.dur || R.v.duration || 0;
function donde() { return R.v.readyState ? R.v.currentTime : R.quiere || 0; }

function reintenta(yaNo) {
  const r = R; if (!r?.d) return;
  if (++r.errores > 3) return falla('El vídeo se ha cortado y no se puede seguir. Comprueba que el ordenador sigue encendido.');
  const en = donde();
  // Si falla tal cual, a la siguiente se pide convertido.
  const cal = r.errores >= 2 && r.d.quality === 0 ? r.d.qualities.find(x => x.value > 0)?.value : r.d.quality;
  setTimeout(() => R === r && carga(r.d.file, { audio: r.d.audioIdx, calidad: cal, desde: en }), yaNo ? 0 : 800);
}
function falla(t) {
  const r = R; if (!r) return;
  r.hls?.destroy(); r.hls = null; r.v.pause(); r.caja.classList.remove('cargando');
  vaciar(r.mensaje, h('p', null, t), h('div.botones', null, r.d && h('button.boton.principal', { onclick: () => { r.errores = 0; carga(r.d.file, { desde: donde() }); } }, 'Reintentar'), h('button.boton', { onclick: salir }, 'Salir')));
}

async function manda(r, ultimo) {
  if (!r?.d || !r.v.readyState || r.mensaje.childElementCount) return;
  const p = r.finado ? r.d.dur : r.v.currentTime;
  try { await api(`/api/play/${r.d.id}/beat`, { pos: p, paused: r.v.paused }, 'BEAT'); }
  catch (e) {
    if (ultimo || R !== r) return;
    if (e.code === 'gone') reintenta(true);
    else if (e.code === 'killed' || e.code === 'screens') falla(e.message);
  }
}
function visible() { if (document.hidden) manda(R); else if (R && !R.v.paused) despierta(); }
async function despierta() { try { R.bloqueo = await navigator.wakeLock?.request('screen'); } catch { } }

function muestra(espera = matchMedia('(hover: hover)').matches ? 1300 : 3500) {
  const r = R; if (!r) return;
  r.caja.classList.remove('quieto'); clearTimeout(r.oculta);
  const quita = () => {
    if (R !== r || r.v.paused) return;
    if (r.arrastra || document.querySelector('dialog[open]')) return void (r.oculta = setTimeout(quita, 1000));
    const f = document.activeElement; if (r.mandos.contains(f)) f.blur(); // un botón ya pulsado no deja los mandos puestos
    r.caja.classList.add('quieto');
  };
  if (!r.v.paused) r.oculta = setTimeout(quita, espera);
}
function alterna() { const v = R.v; if (R.mensaje.childElementCount) return; v.paused ? v.play().catch(() => { }) : v.pause(); }
function salta(s) { R.v.currentTime = Math.min(Math.max(0, R.v.currentTime + s), dur() - 1); muestra(); }
function teclas(e) {
  if (!R || document.querySelector('dialog[open]') || e.ctrlKey || e.metaKey || e.altKey) return;
  const v = R.v, t = e.key.toLowerCase();
  const f = { ' ': alterna, k: alterna, arrowleft: () => salta(-10), arrowright: () => salta(10), arrowup: () => { v.volume = Math.min(1, v.volume + .1); aviso(`Volumen ${Math.round(v.volume * 100)} %`); }, arrowdown: () => { v.volume = Math.max(0, v.volume - .1); aviso(`Volumen ${Math.round(v.volume * 100)} %`); }, m: () => { v.muted = !v.muted; aviso(v.muted ? 'Sin sonido' : 'Con sonido'); }, f: completa, n: () => R.d?.next && carga(R.d.next.file), escape: () => { if (!document.fullscreenElement) salir(); } }[t];
  if (!f || (t === ' ' && e.target.matches?.('button:focus-visible'))) return;
  e.preventDefault(); e.stopPropagation(); f();
}
function completa() {
  const r = R;
  if (document.fullscreenElement) return document.exitFullscreen();
  if (r.caja.requestFullscreen) r.caja.requestFullscreen().then(() => screen.orientation?.lock?.('landscape').catch(() => { })).catch(() => { });
  else try { r.v.webkitEnterFullscreen?.(); } catch { aviso('Espera a que empiece el vídeo'); }
}
document.addEventListener('fullscreenchange', () => { if (R) vaciar(R.bFull, icono(document.fullscreenElement ? 'reducir' : 'completa')); });
function pip() {
  const v = R.v;
  if (document.pictureInPictureElement) return document.exitPictureInPicture();
  if (v.requestPictureInPicture) v.requestPictureInPicture().catch(() => { }); else v.webkitSetPresentationMode?.('picture-in-picture');
}

function pintaTiempo() {
  const r = R; if (!r?.d || r.arrastra) return;
  const t = r.v.currentTime, x = t / dur() * 1000 || 0;
  r.linea.value = x; r.linea.style.setProperty('--v', x / 10 + '%'); r.linea.setAttribute('aria-valuetext', reloj(t)); r.ahora.textContent = reloj(t);
}
function fin() { const r = R; r.finado = true; manda(r).then(() => { if (R !== r) return; if (r.d.next && !r.noSig) carga(r.d.next.file, { desde: undefined }); else salir(); }); }
function ofreceSiguiente() {
  const r = R; if (!r?.d?.next || r.noSig) return;
  const q = dur() - r.v.currentTime;
  if (q > 25 || dur() < 180) { r.proximo.hidden = true; return; }
  if (r.proximo.hidden) {
    r.proximo.hidden = false;
    vaciar(r.proximo, h('p', null, 'A continuación'), h('strong', null, r.d.next.label), h('div.botones', null, h('button.boton.principal', { onclick: () => { r.finado = true; manda(r); carga(r.d.next.file); } }, icono('play'), 'Ver ya'), h('button.boton', { onclick: () => { r.noSig = true; r.proximo.hidden = true; } }, 'Ahora no')));
  }
}

// ---------- Subtítulos ----------

async function ponSub(i) {
  const r = R; r.sub = i; r.cues = []; r.letras.replaceChildren(); r.ultima = null;
  if (i < 0) return;
  const d = r.d, t = setTimeout(() => R === r && aviso('Preparando los subtítulos. En archivos grandes tarda un poco la primera vez.'), 1500);
  try {
    const x = await fetch(`/v/${d.id}/${i}.vtt`); if (!x.ok) throw 0;
    const c = lee_vtt(await x.text());
    if (R === r && r.sub === i && r.d === d) { r.cues = c; pintaLetras(); }
  } catch { if (R === r && r.d === d) { aviso('No se pudieron cargar los subtítulos.', true); r.sub = -1; } }
  clearTimeout(t);
}
function lee_vtt(t) {
  const s = x => x.trim().split(':').reduce((a, b) => a * 60 + parseFloat(b.replace(',', '.')), 0), out = [];
  for (const b of t.replace(/\r/g, '').split(/\n\n+/)) {
    const l = b.split('\n'), k = l.findIndex(x => x.includes('-->')); if (k < 0) continue;
    const [a, z] = l[k].split('-->'); const txt = l.slice(k + 1).join('\n').trim();
    if (txt) out.push({ a: s(a), z: s(z.trim().split(' ')[0]), txt });
  }
  return out;
}
function pintaLetras() {
  const r = R; if (!r?.cues) return;
  const t = r.v.currentTime - r.desvio, l = r.cues.filter(c => t >= c.a && t < c.z), k = l.map(c => c.a + c.txt).join('|');
  if (k === r.ultima) return; r.ultima = k;
  r.letras.dataset.t = lee('letra') || 'm';
  vaciar(r.letras, l.map(c => {
    const p = h('p'); let pila = [p];
    for (const x of c.txt.split(/(<\/?[^>]*>)/)) {
      const m = x.match(/^<(\/?)([ibu])\b/i);
      if (m) { if (m[1]) { if (pila.length > 1) pila.pop(); } else { const e = h(m[2].toLowerCase()); pila.at(-1).append(e); pila.push(e); } }
      else if (!x.startsWith('<')) pila.at(-1).append(x.replace(/&nbsp;/g, ' ').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&').replace(/\{\\[^}]*\}/g, ''));
    }
    return p;
  }));
}

// ---------- Menús ----------

function menu(titulo, grupos) {
  const r = R, d = h('dialog.menu', { 'aria-label': titulo });
  const cierra = () => d.close();
  d.append(...grupos(cierra)); d.addEventListener('close', () => { d.remove(); document.activeElement?.blur?.(); if (R === r) muestra(); });
  d.addEventListener('click', e => { if (e.target === d) cierra(); });
  r.caja.append(d); d.showModal();
}
const op = (t, on, f, sub) => h('button.op', { 'aria-pressed': String(!!on), onclick: f }, h('span', null, t, sub && h('small', null, sub)), on && icono('ok'));
function menuVoz() {
  const r = R, d = r.d;
  menu('Audio y subtítulos', c => [h('div.cols', null,
    d.audio?.length > 0 && h('section', null, h('h3', null, 'Audio'), d.audio.map((a, i) => op(idioma(a.lang), i === d.audioIdx, () => { c(); if (i !== d.audioIdx) { if (a.lang) api('/api/me', { audioPref: a.lang }).catch(() => { }); carga(d.file, { audio: i, calidad: d.quality, desde: donde() }); } }, a.title || (a.ch >= 6 ? 'Envolvente' : '')))),
    h('section', null, h('h3', null, 'Subtítulos'), op('Ninguno', r.sub < 0, () => { c(); ponSub(-1); api('/api/me', { subPref: '' }).catch(() => { }); }), d.subs.map(s => op(idioma(s.lang), r.sub === s.i, () => { c(); ponSub(s.i); if (!s.forced) api('/api/me', { subPref: s.lang }).catch(() => { }); }, s.forced ? 'Solo lo que no está en tu idioma' : s.title)),
      d.subs.length > 0 && h('div.ajuste', null, h('span', null, 'Tamaño'), [['s', 'Pequeño'], ['m', 'Normal'], ['l', 'Grande']].map(([k, t]) => h('button.chip', { 'aria-pressed': String((lee('letra') || 'm') === k), onclick: e => { guarda('letra', k); r.letras.dataset.t = k; e.target.parentNode.querySelectorAll('.chip').forEach(x => x.setAttribute('aria-pressed', x === e.target)); } }, t))),
      d.subs.length > 0 && h('div.ajuste', null, h('span', null, 'Sincronizar'), h('button.chip', { onclick: () => desv(-.5) }, '−0,5 s'), r.txtDesvio = h('b', null, desvTxt()), h('button.chip', { onclick: () => desv(.5) }, '+0,5 s'))))]);
}
const desvTxt = () => (R.desvio > 0 ? '+' : '') + R.desvio.toFixed(1).replace('.', ',').replace('-', '−') + ' s';
function desv(x) { R.desvio += x; R.txtDesvio.textContent = desvTxt(); R.ultima = null; pintaLetras(); }
function etiqCal() { const d = R.d; return d.quality === 0 ? 'Original' : d.quality + 'p'; }
function menuCalidad() {
  const d = R.d, auto = lee('calidad') == null || lee('calidad') === 'auto';
  const pon = q => { q < 0 ? guarda('calidad', 'auto') : guarda('calidad', q); carga(d.file, { audio: d.audioIdx, calidad: q, desde: donde() }); };
  menu('Calidad', c => [h('section', null, h('h3', null, 'Calidad'), op('Automática', auto, () => { c(); pon(-1); }, d.remote ? 'La que se recomienda fuera de casa' : 'La mejor en casa'),
    d.qualities.map(q => op(q.label, !auto && q.value === d.quality, () => { c(); pon(q.value); }, { 0: 'Tal como está en el ordenador', 1080: 'Necesita unos 8 Mb/s', 720: 'Necesita unos 4 Mb/s', 480: 'Para conexiones lentas' }[q.value])))]);
}
