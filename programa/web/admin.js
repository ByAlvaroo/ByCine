// Ajustes: la parte de cada usuario y todo lo del administrador.
import { S, h, vaciar, icono, api, aviso, intenta, ventana, pregunta, hace, peso, plural, reloj, duracion, resol, guarda, lee, foto, srcCartel, img, copiar, norma, instalada } from './nucleo.js';
import { catalogo, refrescaYo, campo, cartel, tarjeta, instalar, pinta, ir, barra } from './app.js';

let E = null; // último estado del administrador
const estado = async () => E = await api('/api/admin/state');
const recarga = async () => { await refrescaYo().catch(() => { }); pinta(scrollY); };

const PEST = [['cuenta', 'Mi cuenta'], ['ahora', 'Ahora'], ['usuarios', 'Usuarios'], ['biblioteca', 'Biblioteca'], ['fichas', 'Fichas por revisar'], ['fuera', 'Fuera de casa'], ['general', 'General']];

export async function ajustes(p) {
  const admin = S.me.admin, act = p[1] || (admin ? 'ahora' : 'cuenta');
  const V = { cuenta, ahora, usuarios: () => p[2] ? usuario(p[2]) : usuarios(), biblioteca, fichas, fuera, general };
  if (!V[act] || (!admin && act !== 'cuenta')) { ir('/ajustes', true); return h('div'); }
  if (admin) await estado();
  const r = await V[act](), cuerpo = r.nodo || r;
  const cuantos = { usuarios: S.me.pending, fichas: E ? E.review.length : 0 };
  const menu = h('nav.pestanas', { 'aria-label': 'Ajustes' }, (admin ? PEST : PEST.slice(0, 1)).map(([k, t]) => h('a', { href: '/ajustes/' + k, 'aria-current': k === act ? 'page' : null }, t, cuantos[k] > 0 && h('b.globo', null, cuantos[k]))));
  return { nodo: h('div.pagina.ajustes', null, h('h1.oculto', null, 'Ajustes'), admin && menu, h('div.panel', null, cuerpo, h('p.firma', null, 'HECHO POR @BYALVARO__'))), limpiar: r.limpiar, lista: () => menu.querySelector('[aria-current]')?.scrollIntoView({ inline: 'center', block: 'nearest' }) };
}
const seccion = (t, ...k) => h('section.caja', null, t && h('h2', null, t), ...k);
function repite(ms, f) { let vivo = true; const t = setInterval(() => { if (vivo && !document.hidden) f().catch(() => { }); }, ms); return () => { vivo = false; clearInterval(t); }; }

// ---------- Mi cuenta ----------

function cuenta() {
  const tema = t => { guarda('tema', t); document.documentElement.dataset.tema = t; document.querySelector('meta[name=theme-color]').content = t === 'claro' ? '#e4edea' : '#17282a'; seg.querySelectorAll('button').forEach(b => b.setAttribute('aria-pressed', b.dataset.v === t)); };
  const seg = h('div.segmentos', null, [['oscuro', 'Oscuro'], ['claro', 'Claro']].map(([v, t]) => h('button', { 'data-v': v, 'aria-pressed': String(document.documentElement.dataset.tema === v), onclick: () => tema(v) }, t)));
  const ID = [['es', 'Español'], ['en', 'Inglés'], ['ca', 'Catalán'], ['gl', 'Gallego'], ['eu', 'Euskera'], ['fr', 'Francés'], ['it', 'Italiano'], ['de', 'Alemán'], ['pt', 'Portugués'], ['ja', 'Japonés'], ['ko', 'Coreano']];
  const sel = (k, primero) => h('select', { onchange: intenta(async e => { await api('/api/me', { [k]: e.target.value }); S.me[k] = e.target.value; aviso('Guardado'); }) }, primero, ID.map(([v, t]) => h('option', { value: v, selected: S.me[k] === v }, t)));
  return h('div', null,
    seccion('Mi cuenta', h('p', null, `Has entrado como ${S.me.name}. Este es el dispositivo número ${S.me.device}.`), h('button.boton', { onclick: async () => { await api('/api/logout', {}).catch(() => { }); location.replace('/'); } }, 'Cerrar sesión')),
    seccion('Aspecto', seg),
    seccion('Idioma al reproducir', h('div.dos', null, h('label.campo', null, h('span', null, 'Audio'), sel('audioPref')), h('label.campo', null, h('span', null, 'Subtítulos'), sel('subPref', h('option', { value: '' }, 'Ninguno'))))),
    !instalada() && seccion('Llevarla como app', instalar()));
}

// ---------- Ahora ----------

const COMO = { direct: 'Tal cual', copy: 'Sin perder calidad', convert: 'Convertido' };
function ahora() {
  const hueco = h('div');
  const pon = () => vaciar(hueco,
    pendientes(),
    seccion('Viendo ahora', E.now.length ? h('ul.lista', null, E.now.map(n => h('li', null, h('div.crece', null, h('strong', null, n.user), h('p', null, `${n.title} ${n.sub}`.trim()), barra(n.pos, n.dur), h('small', null, `${reloj(n.pos)} de ${reloj(n.dur)}${n.paused ? ', en pausa' : ''}. ${n.device} (número ${n.num}), ${n.remote ? 'fuera de casa' : 'en casa'}. ${COMO[n.mode]}${n.mode === 'convert' ? ` a ${n.quality}p` : ''}.`)),
      h('button.boton.fino', { onclick: intenta(async () => { if (await pregunta('Detener la reproducción', `${n.user} dejará de ver «${n.title}» en ese dispositivo.`, 'Detener')) { await api(`/api/admin/plays/${n.id}/stop`, {}); await estado(); pon(); } }) }, 'Detener')))) : h('p.suave', null, 'Nadie está viendo nada en este momento.')),
    seccion('Actividad', E.events.length ? h('ul.registro', null, E.events.slice(0, 60).map(e => h('li', null, h('span', null, h('strong', null, e.user), ' ', e.what), h('small', null, `${e.device}, ${e.ip}, ${hace(e.at)}`)))) : h('p.suave', null, 'Aquí verás quién entra, desde dónde y qué ve.')));
  pon();
  return { nodo: hueco, limpiar: repite(4000, async () => { await estado(); if (!document.querySelector('dialog[open]')) pon(); }) };
}
function pendientes() {
  const l = E.users.flatMap(u => u.devices.filter(d => !d.approved && !d.blocked).map(d => [u, d]));
  return l.length > 0 && h('section.caja.destaca', null, h('h2', null, 'Piden permiso para entrar'), h('ul.lista', null, l.map(([u, d]) => h('li', null, h('div.crece', null, h('strong', null, u.name), h('p', null, descr(d)), h('small', null, `${d.ip}, ${hace(d.last)}`)),
    h('div.botones', null, h('button.boton.fino.principal', { onclick: intenta(async () => { await api(`/api/admin/devices/${d.id}`, { approved: true }); aviso('Dispositivo aprobado'); recarga(); }) }, 'Aprobar'), h('button.boton.fino', { onclick: intenta(async () => { await api(`/api/admin/devices/${d.id}`, { blocked: true }); recarga(); }) }, 'Bloquear'))))));
}
const nomDisp = d => d.name || d.model || 'Dispositivo';
const descr = d => [d.name ? `${d.name} (${d.model})` : d.model, d.os, d.app].filter(Boolean).join(', ');

// ---------- Usuarios ----------

function resumen(l) {
  const c = E.folders.filter(f => l.folders?.includes(f.id)).map(f => f.name);
  return [l.maxDevices ? plural(l.maxDevices, 'dispositivo', 'dispositivos') : 'Dispositivos sin límite', l.maxScreens ? plural(l.maxScreens, 'pantalla a la vez', 'pantallas a la vez') : null, l.approve && 'con permiso previo', l.folders?.length ? `solo ${c.join(', ') || 'nada'}` : null, l.maxAge && `hasta ${l.maxAge} años`, l.maxQuality && `máximo ${l.maxQuality}p`, l.until && `hasta el ${new Date(l.until + 'T12:00').toLocaleDateString('es-ES')}`].filter(Boolean).join(', ');
}
function usuarios() {
  return h('div', null, pendientes(), seccion(null, h('header.cab2', null, h('h2', null, 'Usuarios'), h('a.boton.principal', { href: '/ajustes/usuarios/nuevo' }, icono('mas'), 'Crear usuario')),
    h('ul.lista.pulsable', null, E.users.map(u => h('li', null, h('a', { href: `/ajustes/usuarios/${u.id}` }, h('span.letra', { 'aria-hidden': 'true' }, u.name[0].toUpperCase()), h('span.crece', null, h('strong', null, u.name), u.admin ? h('p', null, u.owner ? 'Administrador principal' : 'Administrador, con acceso a todo') : h('p', null, u.paused ? 'En pausa' : u.expired ? 'Caducado' : resumen(u.limits)), h('small', null, `${plural(u.devices.length, 'dispositivo', 'dispositivos')}, última vez ${hace(u.last)}`)), icono('sig')))))),
    E.users.length < 2 && h('p.suave', null, 'Crea un usuario para cada persona. Solo verán el catálogo y el reproductor: ni subir, ni borrar, ni cambiar títulos.'));
}

function contador(etq, v, ayuda) {
  let n = v || 0; const num = h('output'), pon = () => { num.textContent = n || 'Sin límite'; menos.disabled = !n; };
  const menos = h('button.redondo', { type: 'button', 'aria-label': `Menos ${etq.toLowerCase()}`, onclick: () => { n--; pon(); } }, icono('menos'));
  const el = h('div.contador', { role: 'group', 'aria-label': etq }, h('div.crece', null, h('span', null, etq), h('small', null, ayuda)), h('div.ruedas', null, menos, num, h('button.redondo', { type: 'button', 'aria-label': `Más ${etq.toLowerCase()}`, onclick: () => { n = Math.min(99, n + 1); pon(); } }, icono('mas'))));
  pon(); return { el, get v() { return n; } };
}
const interruptor = (etq, on, ayuda, f) => h('label.interruptor', null, h('span.crece', null, h('span', null, etq), ayuda && h('small', null, ayuda)), h('input', { type: 'checkbox', role: 'switch', checked: !!on, onchange: f }));
const elige = (etq, v, ops, ayuda) => h('label.campo', null, h('span', null, etq), h('select', null, ops.map(([k, t]) => h('option', { value: k, selected: String(k) === String(v) }, t))), ayuda && h('small', null, ayuda));
const clave = () => { const p = ['cine', 'luna', 'faro', 'roble', 'nube', 'trigo', 'marea', 'cometa', 'jazmin', 'tambor', 'pinar', 'velero', 'granito', 'canela', 'farola', 'zafiro'], r = n => crypto.getRandomValues(new Uint32Array(1))[0] % n, saca = () => p.splice(r(p.length), 1)[0]; return `${saca()}-${saca()}-${saca()}-${100 + r(900)}`; };

function usuario(id) {
  const nuevo = id === 'nuevo', u = nuevo ? { name: '', limits: { folders: [] }, devices: [] } : E.users.find(x => x.id === id);
  if (!u) { ir('/ajustes/usuarios', true); return h('div'); }
  const l = u.limits, yo = u.id === S.me.id, puedo = nuevo || !u.admin || yo || S.me.owner;
  const nom = campo('Nombre de usuario', { value: u.name, required: true, maxlength: 30, autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false' });
  const pas = campo(nuevo ? 'Contraseña' : 'Contraseña nueva', { type: 'text', autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', placeholder: nuevo ? 'Vacía, la elige con un enlace' : 'Déjala vacía para no cambiarla' }, nuevo ? 'Lo más cómodo es dejarla vacía: te damos un enlace para mandárselo y la elige esa persona.' : 'Seis caracteres o más, u ocho si es administrador. Si la cambias, tendrá que volver a entrar en todos sus dispositivos.');
  const inP = pas.querySelector('input');
  const disp = contador('Máximo de dispositivos', l.maxDevices, 'Cuántos aparatos distintos puede usar en total.');
  const pant = contador('Pantallas a la vez', l.maxScreens, 'Cuántos vídeos puede ver al mismo tiempo.');
  const apr = interruptor('Aprobar cada dispositivo', l.approve, 'Un aparato nuevo no entra hasta que tú le das paso.');
  const pau = interruptor('Cuenta en pausa', u.paused, 'No puede entrar, pero se conserva todo lo suyo.');
  const todas = !l.folders?.length;
  const cajas = h('div.casillas', { hidden: todas }, E.folders.map(f => h('label', null, h('input', { type: 'checkbox', value: f.id, checked: todas || l.folders.includes(f.id) }), f.name)));
  const solo = interruptor('Elegir qué carpetas ve', !todas, E.folders.length ? 'Si no lo activas, ve toda la videoteca.' : 'Todavía no has añadido ninguna carpeta.', e => { cajas.hidden = !e.target.checked; });
  const edad = elige('Edad máxima', l.maxAge || 0, [[0, 'Sin límite'], [7, 'Hasta 7 años'], [12, 'Hasta 12 años'], [16, 'Hasta 16 años']], 'Con límite, tampoco ve lo que no tiene edad puesta.');
  const cal = elige('Calidad máxima', l.maxQuality || 0, [[0, 'Sin límite'], [1080, '1080p'], [720, '720p'], [480, '480p']], 'Bájala si se corta fuera de casa.');
  const fin = campo('Su acceso caduca el', { type: 'date', value: l.until || '' }, 'Vacío, no caduca nunca.');
  const adm = interruptor('Administrador', u.admin, `Acceso a todo: ve y cambia carpetas, fichas, usuarios y ajustes. No puede borrar tu cuenta ni nombrar a otros.${nuevo || u.admin ? '' : ' Si no le pones contraseña nueva aquí, la elegirá con un enlace.'}`, e => { limites.hidden = e.target.checked; });
  const limites = seccion('Límites', disp.el, pant.el, apr, solo, cajas, h('div.dos', null, edad, cal), fin, pau);
  limites.hidden = !!u.admin;
  const err = h('p.error', { role: 'alert' });
  const marca = x => x.querySelector('input').checked;
  const form = h('form', {
    onsubmit: async e => {
      e.preventDefault(); err.textContent = '';
      const folders = marca(solo) ? [...cajas.querySelectorAll('input:checked')].map(x => x.value) : [];
      if (!marca(adm) && marca(solo) && !folders.length) return void (err.textContent = 'Marca al menos una carpeta o desactiva «Elegir qué carpetas ve».');
      const name = nom.querySelector('input').value.trim(), pass = inP.value;
      try {
        const r = await api('/api/admin/users', { id: nuevo ? '' : u.id, name, pass, paused: marca(pau), admin: S.me.owner && !u.owner ? marca(adm) : undefined, limits: { maxDevices: disp.v, maxScreens: pant.v, approve: marca(apr), folders, maxAge: +edad.querySelector('select').value, maxQuality: +cal.querySelector('select').value, until: fin.querySelector('input').value } });
        if (nuevo || r.invite) { await compartir(name, pass, r.invite); ir('/ajustes/usuarios'); } else { aviso('Cambios guardados'); recarga(); }
      } catch (x) { err.textContent = x.message; }
    }
  }, seccion(nuevo ? 'Usuario nuevo' : u.name, h('div.dos', null, nom, h('div.conboton', null, pas, h('button.boton.fino', { type: 'button', onclick: () => { inP.value = clave(); } }, 'Inventar una'))), S.me.owner && !u.owner && adm, !puedo && h('p.suave', null, 'Es administrador: solo el principal puede cambiar su cuenta.')),
    limites,
    err, h('div.botones.pegado', null, puedo && h('button.boton.principal', null, nuevo ? 'Crear usuario' : 'Guardar cambios'), h('a.boton', { href: '/ajustes/usuarios' }, 'Volver'),
      !nuevo && !u.owner && !yo && puedo && h('button.boton', { type: 'button', onclick: intenta(async () => { if (await pregunta(`Enlace para ${u.name}`, 'Con él elige una contraseña nueva y entra. Si tenía otro enlace sin usar, deja de valer.', 'Crear enlace')) compartir(u.name, '', (await api('/api/admin/invite', { user: u.id })).invite); }) }, 'Enlace de invitación'),
      !nuevo && !u.owner && !yo && puedo && h('button.boton.peligro', { type: 'button', onclick: intenta(async () => { if (await pregunta(`Borrar a ${u.name}`, 'Se cierra su sesión en todos sus dispositivos y se pierde por dónde iba en cada película. No se puede deshacer.', 'Borrar usuario')) { await api(`/api/admin/users/${u.id}`, undefined, 'DELETE'); aviso('Usuario borrado'); await refrescaYo(); ir('/ajustes/usuarios'); } }) }, 'Borrar usuario')));
  return h('div', null, form, !nuevo && seccion('Dispositivos', u.devices.length ? h('ul.lista', null, u.devices.map(d => dispositivo(d, u))) : h('p.suave', null, 'Todavía no ha entrado desde ninguno.')));
}
function dispositivo(d, u) {
  const pon = async c => { await api(`/api/admin/devices/${d.id}`, c); recarga(); };
  const est = d.blocked ? 'Bloqueado' : !d.approved ? 'Esperando permiso' : d.watching ? `Viendo ${d.watching}` : d.active ? 'Con la sesión abierta' : 'Sesión cerrada';
  return h('li.disp', null, h('span.numero', { title: 'Número de dispositivo' }, d.num), h('div.crece', null, h('strong', null, nomDisp(d)),
    h('p', null, [d.name && d.model, d.os, d.app, d.screen && `pantalla ${d.screen.replace('x', '×')}`].filter(Boolean).join(', ')),
    h('small', null, `${est}. Última vez ${hace(d.last)} ${d.remote ? 'fuera de casa' : 'en casa'} (${d.ip}). Entró por primera vez ${hace(d.first)}.`)),
    h('div.botones', null, !d.approved && !d.blocked && h('button.boton.fino.principal', { onclick: intenta(() => pon({ approved: true })) }, 'Aprobar'),
      h('button.boton.fino', { onclick: () => renombra(d, pon) }, 'Poner nombre'),
      d.num !== S.me.device && h('button.boton.fino', { onclick: intenta(() => pon({ blocked: !d.blocked, approved: d.blocked ? true : undefined })) }, d.blocked ? 'Desbloquear' : 'Bloquear'),
      d.num !== S.me.device && h('button.boton.fino', { onclick: intenta(async () => { if (await pregunta('Quitar dispositivo', `Se cierra la sesión en ${nomDisp(d)} y deja libre un hueco. ${u.name} podrá volver a entrar con su contraseña.`, 'Quitar')) { await api(`/api/admin/devices/${d.id}`, undefined, 'DELETE'); recarga(); } }) }, 'Quitar')));
}
function renombra(d, pon) {
  const c = campo('Nombre', { value: d.name, maxlength: 40, placeholder: 'iPad del salón' });
  const cierra = ventana(`Dispositivo número ${d.num}`, h('form.cuerpo', { onsubmit: intenta(async e => { e.preventDefault(); const v = c.querySelector('input').value; cierra(); await pon({ name: v }); }) }, c, h('div.botones', null, h('button.boton.principal', null, 'Guardar nombre'))));
}
async function compartir(name, pass, invite) {
  const rem = await api('/api/admin/remote').catch(() => ({}));
  const url = (rem.on ? rem.url : E.urls[0] || location.origin).replace(/\/$/, '');
  const texto = invite ? `${url}/entrar#${invite}` : `Entra en ${url}\nUsuario: ${name}\nContraseña: ${pass}`;
  return new Promise(ok => {
    const c = ventana(invite ? `Invita a ${name}` : `${name} ya puede entrar`, h('div.cuerpo', null, invite && h('p', null, 'Mándale este enlace. Al abrirlo elige su contraseña y entra, desde el móvil, la tablet o el ordenador.'), h('pre.datos-acceso', null, texto),
      h('p.suave', null, invite ? 'Sirve una sola vez y caduca a los 7 días. Quien lo abra entra como esa persona, así que mándaselo solo a ella.' : 'Cópialo ahora: la contraseña no se vuelve a mostrar.'),
      !rem.on && h('p.error', null, 'Esta dirección solo funciona en la WiFi de tu casa. Para que entre desde la suya, activa antes «Fuera de casa» y crea el enlace después.'),
      h('div.botones', null, h('button.boton.principal', { onclick: () => copiar(texto) }, invite ? 'Copiar enlace' : 'Copiar'), navigator.share && h('button.boton', { onclick: () => navigator.share(invite ? { text: `${name}, entra aquí para ver ${S.me.app}: ${texto}` } : { text: texto }).catch(() => { }) }, 'Compartir'), h('button.boton', { onclick: () => c() }, 'Listo'))), { alCerrar: ok });
  });
}

// ---------- Biblioteca ----------

const TIPOS = [['auto', 'Películas y series', 'Distingue solo unas de otras por el nombre'], ['movies', 'Solo películas', 'Cada vídeo es una película'], ['shows', 'Solo series', 'Cada carpeta es una serie'], ['other', 'Otros vídeos', 'Vídeos tuyos: no busca ficha en internet']];
function progreso(s) {
  if (!s.running) return s.last && new Date(s.last).getFullYear() > 2000 ? h('p.suave', null, `Última revisión ${hace(s.last)}.${s.added ? ` ${plural(s.added, 'vídeo nuevo', 'vídeos nuevos')}.` : ''}${s.removed ? ` ${plural(s.removed, 'vídeo que ya no está', 'vídeos que ya no están')}.` : ''}`, s.error && h('span.error', null, ` ${s.error}.`)) : null;
  return h('div.progreso', { role: 'status' }, h('p', null, h('strong', null, s.step), s.total > 0 ? ` ${s.done} de ${s.total}` : s.done ? ` ${s.done}` : ''), h('div.via2', { class: s.total ? '' : 'sinfin' }, h('i', { style: { width: s.total ? s.done / s.total * 100 + '%' : '30%' } })), h('small', null, s.now));
}
function biblioteca() {
  const hueco = h('div'); let corria = E.scan.running;
  const quita = f => intenta(async () => { if (await pregunta(`Quitar «${f.name}»`, 'Desaparece de la videoteca. Los archivos no se tocan.', 'Quitar carpeta')) { await api(`/api/admin/folders/${f.id}`, undefined, 'DELETE'); await estado(); await refrescaYo(); pon(); } });
  const fila = f => h('li', null, icono('carpeta'), h('div.crece', null, h('strong', null, f.name), h('p', null, `${TIPOS.find(t => t[0] === f.kind)[1]}, ${plural(f.files, 'vídeo', 'vídeos')}, ${peso(f.size)}`), h('small.ruta', null, f.path), f.offline && !f.node && h('small.error', null, 'No está disponible. En cuanto conectes el disco, vuelve a salir solo.')),
    !f.node && h('div.botones', null, h('button.boton.fino', { onclick: () => cambiaCarpeta(f) }, 'Cambiar'), h('button.boton.fino', { onclick: quita(f) }, 'Quitar')));
  const pon = () => {
    const mias = E.folders.filter(f => !f.node);
    vaciar(hueco,
      seccion(null, h('header.cab2', null, h('h2', null, 'Carpetas de este ordenador'), h('button.boton.principal', { onclick: () => explorador(async () => { await estado(); pon(); }) }, icono('mas'), 'Añadir carpetas')),
        !E.settings.ffmpeg && h('p.error', null, 'Falta la carpeta «ffmpeg» junto a ByCine.exe. Descomprime el zip entero y ábrelo desde ahí.'),
        mias.length ? h('ul.lista', null, mias.map(fila)) : h('p.suave', null, 'Elige las carpetas donde tienes tus películas y series. Pueden ser varias y de discos distintos. Se lee todo lo que haya dentro, y los archivos se quedan donde están.'),
        progreso(E.scan), (E.folders.length > 0 || E.nodes.length > 0) && !E.scan.running && h('div.botones', null, h('button.boton', { onclick: intenta(async () => { await api('/api/admin/scan', {}); await estado(); pon(); }) }, 'Buscar cambios'))),
      seccion(null, h('header.cab2', null, h('h2', null, 'Otros ordenadores'), h('button.boton', { onclick: () => vincula() }, icono('mas'), 'Añadir ordenador')),
        E.nodes.length ? h('ul.lista', null, E.nodes.map(n => h('li.nodo', null, h('div.cabnodo', null, h('div.crece', null, h('strong', null, n.name), h('p', { class: n.online ? 'si' : 'error' }, n.online ? 'Conectado' : n.error && n.error !== 'Está apagado o sin conexión.' ? n.error : 'Apagado o sin conexión'), h('small.ruta', null, `${n.url}, ${plural(n.files, 'vídeo', 'vídeos')}, ${peso(n.size)}`)),
          h('div.botones', null, h('button.boton.fino', { onclick: () => vincula(n) }, 'Cambiar'), h('button.boton.fino', { onclick: intenta(async () => { if (await pregunta(`Quitar «${n.name}»`, 'Sus vídeos desaparecen de tu videoteca. En ese ordenador no se toca nada.', 'Quitar ordenador')) { await api(`/api/admin/nodes/${n.id}`, undefined, 'DELETE'); await estado(); await refrescaYo(); pon(); } }) }, 'Quitar'))),
          E.folders.some(f => f.node === n.id) && h('ul.lista', null, E.folders.filter(f => f.node === n.id).map(fila))))) : h('p.suave', null, 'Suma los vídeos de tu portátil o de otro PC. Salen todos juntos en el mismo catálogo, con los mismos usuarios.'),
        comparte()),
      E.bad.length > 0 && seccion(`${plural(E.bad.length, 'archivo que no se puede', 'archivos que no se pueden')} leer`, h('ul.registro', null, E.bad.map(b => h('li', null, h('span.ruta', null, b.path), h('small', null, b.why))))));
  };
  const comparte = () => {
    const s = E.share, dir = E.urls[0] || location.origin;
    const manda = async d => { await api('/api/admin/share', d); await estado(); pon(); };
    return h('div.comparte', null, interruptor('Compartir los vídeos de este ordenador', s.on, 'Actívalo en el ordenador que tiene los vídeos, no en el principal.', intenta(e => manda({ on: e.target.checked }))),
      s.on && h('div.enlace-listo', null, h('p', null, 'En el ordenador principal, entra en Biblioteca, pulsa «Añadir ordenador» y pon esto:'), h('dl.detalles', null, h('div', null, h('dt', null, 'Dirección'), h('dd', null, h('strong', null, dir))), h('div', null, h('dt', null, 'Código'), h('dd', null, h('strong.codigo', null, s.code)))),
        h('div.botones', null, h('button.boton', { onclick: () => copiar(`Dirección: ${dir}\nCódigo: ${s.code}`) }, 'Copiar'), h('button.boton', { onclick: intenta(async () => { if (await pregunta('Cambiar el código', 'El ordenador que usa el código de ahora dejará de ver estos vídeos hasta que pongas el nuevo.', 'Cambiar código')) await manda({ on: true, new: true }); }) }, 'Cambiar código')),
        h('p.suave', null, 'Con este código se pueden ver los vídeos de este ordenador, pero no cambiar nada. Si los dos ordenadores están en casas distintas, activa aquí «Fuera de casa» y usa ese enlace como dirección.')));
  };
  const vincula = n => {
    const d = campo('Dirección', { value: n?.url || '', required: true, placeholder: 'http://192.168.1.30:8420', autocapitalize: 'none', spellcheck: 'false', autocomplete: 'off' });
    const k = campo('Código', { required: !n, placeholder: n ? 'Déjalo vacío para no cambiarlo' : 'XXXX-XXXX-XXXX', autocapitalize: 'characters', spellcheck: 'false', autocomplete: 'off' });
    const m = campo('Nombre', { value: n?.name || '', maxlength: 30, placeholder: 'Portátil' }, 'Si lo dejas vacío, se usa el nombre de ese ordenador.');
    const err = h('p.error', { role: 'alert' }), b = h('button.boton.principal', null, n ? 'Guardar cambios' : 'Vincular'), val = x => x.querySelector('input').value;
    const c = ventana(n ? `Cambiar «${n.name}»` : 'Añadir ordenador', h('form.cuerpo', { onsubmit: async e => { e.preventDefault(); err.textContent = ''; b.disabled = true; b.textContent = 'Conectando…'; try { const r = await api('/api/admin/nodes', { id: n?.id || '', url: val(d), code: val(k), name: val(m) }); c(); aviso(`${r.name} vinculado`); await estado(); pon(); } catch (x) { err.textContent = x.message; b.disabled = false; b.textContent = n ? 'Guardar cambios' : 'Vincular'; } } },
      !n && h('ol.pasos-texto', null, h('li', null, 'Abre ByCine en el otro ordenador y crea allí su cuenta.'), h('li', null, 'Entra en Ajustes, Biblioteca, y añade sus carpetas.'), h('li', null, 'Activa «Compartir los vídeos de este ordenador» y copia aquí lo que te sale.')), d, k, m, err, h('div.botones', null, b)));
  };
  const cambiaCarpeta = f => {
    const n = campo('Nombre', { value: f.name, maxlength: 40 }), t = tipos(f.kind);
    const c = ventana('Cambiar carpeta', h('form.cuerpo', { onsubmit: intenta(async e => { e.preventDefault(); await api('/api/admin/folders', { id: f.id, name: n.querySelector('input').value, kind: t.v }); c(); await estado(); pon(); }) }, n, t.el, h('div.botones', null, h('button.boton.principal', null, 'Guardar cambios'))));
  };
  pon();
  let vuelta = 0;
  return { nodo: hueco, limpiar: repite(1500, async () => { if (!E.scan.running && !corria && ++vuelta % 6) return; await estado(); if (corria && !E.scan.running) await refrescaYo(); corria = E.scan.running; if (!document.querySelector('dialog[open]') && !hueco.contains(document.activeElement?.closest('input'))) pon(); }) };
}
function tipos(v) {
  const n = 'tipo' + Math.random();
  const el = h('fieldset.opciones', null, h('legend', null, 'Qué hay dentro'), TIPOS.map(([k, t, d]) => h('label', null, h('input', { type: 'radio', name: n, value: k, checked: k === v }), h('span', null, t, h('small', null, d)))));
  return { el, get v() { return el.querySelector('input:checked').value; } };
}
function explorador(hecho) {
  const sel = new Map(), t = tipos('auto'); let cierra, aqui = null;
  const lista = h('div.exp'), elegidas = h('div.elegidas'), pie = h('div.botones.fijo'), err = h('div.error', { role: 'alert' });
  const marcar = (ruta, si) => { si ? sel.set(ruta, 1) : sel.delete(ruta); pinta(); };
  const pinta = () => {
    const l = [...sel.keys()];
    lista.querySelectorAll('input[data-ruta]').forEach(i => { i.checked = sel.has(i.dataset.ruta); });
    vaciar(elegidas, l.length > 0 && h('ul', { 'aria-label': 'Carpetas elegidas' }, l.map(r => h('li', null, h('span.ruta', null, r), h('button.redondo', { type: 'button', 'aria-label': `Quitar ${r}`, onclick: () => marcar(r, false) }, icono('cerrar'))))),
      l.length > 0 && t.el);
    vaciar(pie, h('button.boton.principal', { type: 'button', disabled: !l.length, onclick: anade }, l.length > 1 ? `Añadir ${l.length} carpetas` : l.length ? 'Añadir carpeta' : 'Marca una o varias carpetas'));
  };
  const anade = async e => {
    const b = e.currentTarget; b.disabled = true; b.textContent = 'Comprobando…'; err.replaceChildren();
    try {
      const r = await api('/api/admin/folders', { paths: [...sel.keys()], kind: t.v });
      hecho();
      if (!r.fails.length) { cierra(); return aviso(r.added > 1 ? `${r.added} carpetas añadidas` : 'Carpeta añadida'); }
      sel.clear(); r.fails.forEach(f => sel.set(f.path, 1));
      vaciar(err, r.added > 0 && h('p', null, r.added > 1 ? `${r.added} añadidas. Estas no:` : r.added ? 'Una añadida. Estas no:' : ''), r.fails.map(f => h('p', null, `${f.path}: ${f.error}`)));
    } catch (x) { err.textContent = x.message; }
    pinta(); err.scrollIntoView({ block: 'end' });
  };
  const casilla = (ruta, nombre) => h('label.toca', { title: `Elegir ${nombre}` }, h('input', { type: 'checkbox', 'data-ruta': ruta, 'aria-label': `Elegir ${nombre}`, checked: sel.has(ruta), onchange: e => marcar(ruta, e.target.checked) }));
  const abre = intenta(async p => {
    const r = await api('/api/admin/browse?path=' + encodeURIComponent(p)); aqui = r.path;
    vaciar(lista, h('div.migas', null, r.path ? [h('button.boton.fino', { type: 'button', onclick: () => abre(r.up) }, icono('atras'), 'Subir'), h('span.ruta', null, r.path)] : h('span', null, 'Marca las que quieras, también de discos distintos')),
      h('ul.explora', null, r.path && h('li.esta', null, casilla(r.path, 'esta carpeta entera'), h('span', null, 'Esta carpeta entera', r.videos > 0 && h('small', null, plural(r.videos, 'vídeo suelto', 'vídeos sueltos'))))
        , r.dirs.map(d => h('li', null, casilla(d.path, d.name), h('button', { type: 'button', onclick: () => abre(d.path) }, icono('carpeta'), d.name, icono('sig'))))));
  });
  const area = h('textarea', { rows: 3, placeholder: 'D:\\Pelis\n\\\\PORTATIL\\Series', 'aria-label': 'Rutas', spellcheck: 'false', autocapitalize: 'none' });
  const escribe = h('details.escribe', null, h('summary', null, 'Escribir o pegar rutas'), h('p.suave', null, 'Una por línea. Valen también las carpetas compartidas de tu red, como \\\\PORTATIL\\Series.'), area,
    h('button.boton.fino', { type: 'button', onclick: () => { area.value.split('\n').map(x => x.trim().replace(/^"|"$/g, '')).filter(Boolean).forEach(x => sel.set(x, 1)); area.value = ''; escribe.open = false; pinta(); elegidas.scrollIntoView({ block: 'nearest' }); } }, 'Poner en la lista'));
  cierra = ventana('Añadir carpetas', h('div.cuerpo', null, lista, escribe, elegidas, err, pie), { ancha: true });
  abre(''); pinta();
}

// ---------- Fichas ----------

function fichas() {
  const sin = !E.settings.tmdb && !E.review.length && E.scan.running, l = [...E.review].sort((a, b) => (a.status === 'none') - (b.status === 'none'));
  return h('div', null, seccion('Fichas por revisar', sin ? h('p', null, 'Se están buscando. Vuelve en un rato.') :
    l.length ? h('p.suave', null, 'Son las que ByCine no tiene claras. Confírmalas o busca la buena.') : h('p.suave', null, 'Todo encontrado. No queda nada por revisar.'),
    !sin && h('ul.lista.revisa', null, l.map(c => h('li', null, h('a.mini', { href: `/t/${c.id}` }, cartel(c)), h('div.crece', null, h('strong', null, c.name), h('p', null, [c.kind === 'show' ? 'Serie' : 'Película', c.year].filter(Boolean).join(', ')), h('small', null, c.status === 'review' ? 'Se parece, pero no es seguro' : 'No se ha encontrado')),
      h('div.botones', null, c.status === 'review' && h('button.boton.fino.principal', { onclick: intenta(async () => { await api(`/api/admin/title/${c.id}/match`, { ok: true }); recarga(); }) }, 'Es correcta'), h('button.boton.fino', { onclick: async () => busca(await api(`/api/title/${c.id}`), recarga) }, 'Buscar otra'))))),
    !sin && l.some(c => c.status === 'none') && h('div.botones', null, h('button.boton', { onclick: intenta(async () => { await api('/api/admin/scan?all=1', {}); ir('/ajustes/biblioteca'); }) }, 'Volver a buscarlas todas'))));
}

export function busca(t, hecho) {
  const c = t.card, sale = h('div.hallazgos'), q = h('input', { type: 'search', value: t.guess || c.name, 'aria-label': 'Título' }), an = h('input', { inputmode: 'numeric', maxlength: 4, placeholder: 'Año', 'aria-label': 'Año', class: 'ano' });
  const k = h('select', { 'aria-label': 'Tipo' }, h('option', { value: 'movie', selected: c.kind !== 'show' }, 'Película'), h('option', { value: 'show', selected: c.kind === 'show' }, 'Serie'));
  let cierra;
  const va = async () => {
    vaciar(sale, h('p.suave', null, 'Buscando…'));
    try {
      const r = await api(`/api/admin/search?kind=${k.value}&q=${encodeURIComponent(q.value)}&year=${encodeURIComponent(an.value)}`);
      vaciar(sale, r.length ? r.map(x => h('button.hallazgo', { onclick: intenta(async () => { vaciar(sale, h('p.suave', null, 'Trayendo la ficha…')); const d = await api(`/api/admin/title/${c.id}/match`, { tmdb: x.id, ref: x.ref, kind: k.value }); await catalogo(); cierra(); aviso('Ficha cambiada'); if (location.pathname.startsWith('/t/') && d.id !== c.id) ir(`/t/${d.id}`, true); else hecho?.(); }) }, h('span.mini', null, cartel({ name: x.name, poster: x.poster })), h('span', null, h('strong', null, x.name, x.year ? ` (${x.year})` : ''), x.original !== x.name && h('small', null, x.original), h('span.que', null, x.overview)))) : h('p.suave', null, 'Nada con ese nombre. Prueba con el título original o sin el año.'));
    } catch (e) { vaciar(sale, h('p.error', null, e.message)); }
  };
  cierra = ventana('Buscar la ficha', h('div.cuerpo', null, h('form.buscaficha', { onsubmit: e => { e.preventDefault(); va(); } }, q, an, k, h('button.boton.principal', null, 'Buscar')), sale), { ancha: true });
  va();
}

export function editar(t, hecho) {
  const c = t.card;
  const n = campo('Título', { value: c.name, required: true, maxlength: 200 }), a = campo('Año', { value: c.year || '', inputmode: 'numeric', maxlength: 4 });
  const e = elige('Edad recomendada', c.age, [[-1, 'Sin poner'], [0, 'Todos los públicos'], [7, '7 años'], [12, '12 años'], [16, '16 años'], [18, '18 años'], ...([-1, 0, 7, 12, 16, 18].includes(c.age) ? [] : [[c.age, `${c.age} años`]])]);
  const g = campo('Categorías', { value: (c.genres || []).join(', ') }, 'Separadas por comas. Puedes inventarte las tuyas.');
  const area = (etq, v, filas, ay) => h('label.campo', null, h('span', null, etq), h('textarea', { rows: filas, value: v }), ay && h('small', null, ay));
  const s = area('Sinopsis', t.overview || '', 5), d = campo('Dirección', { value: (t.crew || []).filter(p => p.role?.includes('Dirección')).map(p => p.name).join(', ') });
  const r = area('Reparto', (t.cast || []).map(p => p.role ? `${p.name} = ${p.role}` : p.name).join('\n'), 8, 'Uno por línea. Con «Nombre = Personaje» sale también el papel.');
  const v = x => x.querySelector('input, textarea, select').value;
  const arch = h('input', { type: 'file', accept: 'image/jpeg,image/png', hidden: true, onchange: intenta(async ev => { const f = ev.target.files[0]; if (!f) return; await api(`/api/admin/title/${c.id}/poster`, f); await catalogo(); cierra(); aviso('Cartel cambiado'); hecho?.(); }) });
  const err = h('p.error', { role: 'alert' });
  const cierra = ventana('Editar ficha', h('form.cuerpo', {
    onsubmit: async ev => {
      ev.preventDefault();
      try {
        await api(`/api/admin/title/${c.id}`, { name: v(n), year: parseInt(v(a)) || 0, age: +v(e), overview: v(s), genres: v(g).split(',').map(x => x.trim()).filter(Boolean), directors: v(d).split(',').map(x => x.trim()).filter(Boolean), cast: v(r).split('\n').map(x => { const [p, ...q] = x.split('='); return { name: p.trim(), role: q.join('=').trim() }; }).filter(x => x.name) });
        await catalogo(); cierra(); aviso('Ficha guardada'); hecho?.();
      } catch (x) { err.textContent = x.message; }
    }
  }, c.kind !== 'video' && h('div.botones', null, h('button.boton', { type: 'button', onclick: () => { cierra(); busca(t, hecho); } }, icono('buscar'), 'Buscar otra ficha'), h('button.boton', { type: 'button', onclick: () => arch.click() }, 'Cambiar cartel')), c.kind === 'video' && h('div.botones', null, h('button.boton', { type: 'button', onclick: () => arch.click() }, 'Cambiar cartel')), arch,
    n, h('div.dos', null, a, e), g, s, d, r, err, h('div.botones.pegado', null, h('button.boton.principal', null, 'Guardar ficha'))), { ancha: true });
}

// ---------- Fuera de casa ----------

async function fuera() {
  const hueco = h('div');
  const pon = r => vaciar(hueco, seccion('Que tu familia y tus amigos entren desde su casa', h('p', null, 'Con Tailscale, un programa gratuito que instalas solo tú, este ordenador tiene una dirección segura (https) que funciona desde cualquier sitio. Los demás solo abren el enlace.'),
    h('ol.pasos', null,
      paso('Instala Tailscale en este ordenador', r.installed, h('a.boton', { href: 'https://tailscale.com/download/windows', target: '_blank', rel: 'noopener' }, 'Descargar Tailscale')),
      paso('Ábrelo e inicia sesión', r.logged, r.installed && h('p.suave', null, 'Tiene su icono junto al reloj de Windows. Vale tu cuenta de Google, Microsoft o GitHub.')),
      paso('Activa tu enlace', r.on, r.logged && h('div', null, r.approve && h('p', null, 'Tailscale te pide permiso la primera vez. ', h('a', { href: r.approve, target: '_blank', rel: 'noopener' }, 'Abre esta página, acepta'), ' y vuelve a pulsar el botón.'), h('button.boton.principal', { onclick: cambia(true) }, 'Activar enlace')))),
    r.msg && h('p.error', null, r.msg),
    r.on && h('div.enlace-listo', null, h('p', null, 'Tu enlace'), h('strong', null, r.url), h('div.botones', null, h('button.boton.principal', { onclick: () => copiar(r.url) }, 'Copiar enlace'), h('button.boton', { onclick: cambia(false) }, 'Desactivar')), h('p.suave', null, 'La primera vez puede tardar unos diez minutos en funcionar.')),
    !r.on && h('div.botones', null, h('button.boton', { onclick: intenta(async () => pon(await api('/api/admin/remote'))) }, 'Comprobar otra vez'))),
    seccion('En tu casa', h('p', null, 'Con la misma WiFi, entra por aquí. Va más rápido y no gasta internet:'), E.urls.map(u => h('p.url', null, h('strong', null, u), h('button.boton.fino', { onclick: () => copiar(u) }, 'Copiar')))),
    seccion('Calidad fuera de casa', h('p.suave', null, 'De tu ordenador sale tanto vídeo como permita la velocidad de subida de tu internet. Con 720p, cada persona gasta unos 4 Mb/s de subida.'),
      h('select', { 'aria-label': 'Calidad fuera de casa', onchange: intenta(async e => { await api('/api/admin/settings', { remoteQuality: +e.target.value }); aviso('Guardado'); }) }, [[0, 'Original'], [1080, '1080p'], [720, '720p'], [480, '480p']].map(([v, t]) => h('option', { value: v, selected: E.settings.remoteQuality === v }, t)))));
  const cambia = on => intenta(async e => { const b = e.currentTarget; b.disabled = true; b.textContent = on ? 'Activando…' : 'Desactivando…'; try { pon(await api('/api/admin/remote', { on })); } catch (x) { pon(await api('/api/admin/remote')); throw x; } });
  const paso = (t, ok, mas) => h('li', { class: ok ? 'hecho' : '' }, h('strong', null, t), ok ? h('span.si', null, icono('ok'), 'Hecho') : mas);
  pon(await api('/api/admin/remote'));
  return hueco;
}

// ---------- General ----------

function claveTMDB(hecho) {
  const c = campo('Clave de TMDB', { autocomplete: 'off', spellcheck: 'false', placeholder: E.settings.tmdb ? `Guardada, ${E.settings.tmdb}` : '', required: true }), err = h('p.error', { role: 'alert' }), b = h('button.boton.principal', null, 'Guardar clave');
  return h('form', { onsubmit: async e => { e.preventDefault(); b.disabled = true; err.textContent = ''; try { await api('/api/admin/settings', { tmdb: c.querySelector('input').value }); aviso('Clave guardada. Buscando las fichas.'); await estado(); hecho?.(); } catch (x) { err.textContent = x.message; } b.disabled = false; } },
    h('ol.pasos-texto', null, h('li', null, 'Crea una cuenta gratis en ', h('a', { href: 'https://www.themoviedb.org/signup', target: '_blank', rel: 'noopener' }, 'themoviedb.org'), '.'), h('li', null, 'Entra en ', h('a', { href: 'https://www.themoviedb.org/settings/api', target: '_blank', rel: 'noopener' }, 'los ajustes de tu cuenta, apartado API'), ', y pide una clave para uso personal.'), h('li', null, 'Copia la «Clave de la API» y pégala aquí.')),
    c, err, h('div.botones', null, b));
}
function general() {
  const s = E.settings, n = campo('Nombre de tu videoteca', { value: s.name, maxlength: 24 }, 'Es el nombre que verá todo el mundo, también en el icono de la app.');
  return h('div', null,
    seccion('Nombre', h('form', { onsubmit: intenta(async e => { e.preventDefault(); await api('/api/admin/settings', { name: n.querySelector('input').value }); aviso('Nombre guardado'); setTimeout(() => location.reload(), 500); }) }, n, h('div.botones', null, h('button.boton.principal', null, 'Guardar nombre')))),
    seccion('Fichas automáticas', h('p', null, s.tmdb ? 'Las fichas vienen de TMDB. Lo que no esté allí se busca en Wikidata, Wikipedia y TVmaze.' : 'Los carteles, las sinopsis y los actores se ponen solos, sin que hagas nada. Salen de Wikidata, Wikipedia y TVmaze.'),
      h('p.suave', null, s.tmdb ? 'Tu clave se queda en este ordenador.' : 'Si quieres más calidad, pon una clave gratuita de TMDB: carteles más nítidos, imágenes de fondo, notas y la sinopsis en español de cada capítulo. Tarda unos cinco minutos y se hace una sola vez.'), claveTMDB(() => ir('/ajustes/biblioteca'))),
    seccion('Este ordenador', interruptor('Arrancar con Windows', s.autostart, 'Así la videoteca está lista siempre que el ordenador esté encendido.', intenta(async e => { await api('/api/admin/settings', { autostart: e.target.checked }); aviso('Guardado'); })),
      h('dl.detalles', null, h('div', null, h('dt', null, 'Convierte vídeo con'), h('dd', null, s.encoder || 'Nada: falta FFmpeg')), h('div', null, h('dt', null, 'Datos guardados en'), h('dd.ruta', null, s.data)), h('div', null, h('dt', null, 'Versión'), h('dd', null, S.me.version)))),
    seccion('Créditos', h('p.suave', null, 'Datos de Wikidata (CC0). Textos de ', h('a', { href: 'https://es.wikipedia.org', target: '_blank', rel: 'noopener' }, 'Wikipedia'), ' y datos e imágenes de series de ', h('a', { href: 'https://www.tvmaze.com', target: '_blank', rel: 'noopener' }, 'TVmaze'), ', con licencia CC BY-SA. Con clave, datos y carteles de TMDB: este producto usa la API de TMDB, pero no está avalado ni certificado por TMDB. El vídeo se convierte con FFmpeg, software libre con licencia GPL.')));
}

// ---------- Primeros pasos ----------

const guia = () => [
  ['Añade la carpeta de tus vídeos', E.folders.length > 0, '/ajustes/biblioteca', 'Elegir carpeta'],
  ['Crea un usuario para cada persona', E.users.length > 1, '/ajustes/usuarios/nuevo', 'Crear usuario'],
];
const pasosGuia = () => h('ol.pasos', null, guia().map(([t, ok, r, b, x]) => h('li', { class: ok ? 'hecho' : '' }, h('strong', null, t), ok ? h('span.si', null, icono('ok'), 'Hecho') : h('div', null, x && h('p.suave', null, x), h('a.boton.principal', { href: r }, b)))));
export async function bienvenida() {
  await estado();
  return { nodo: h('section.vacio.guia', null, h('h1.titular', null, 'Tu cine, en tu ordenador'), E.scan.running ? progreso(E.scan) : null, pasosGuia()), limpiar: E.scan.running ? repite(2500, async () => { await refrescaYo(); if (S.cat.length || !(await estado()).scan.running) pinta(); }) : null };
}
export async function pasosPendientes() {
  await estado();
  if (guia().every(x => x[1]) || lee('singuia')) return null;
  const s = h('section.caja.destaca.guia', null, h('header.cab2', null, h('h2', null, 'Te falta poco'), h('button.boton.fino', { onclick: () => { guarda('singuia', 1); s.remove(); } }, 'Ocultar')), pasosGuia());
  return s;
}
