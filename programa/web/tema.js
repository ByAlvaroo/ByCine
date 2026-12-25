(function () {
  var t = null;
  try { t = localStorage.getItem('tema'); } catch (e) {}
  if (t !== 'claro' && t !== 'oscuro') t = 'oscuro';
  document.documentElement.dataset.tema = t;
  var m = document.querySelector('meta[name=theme-color]');
  if (m) m.content = t === 'claro' ? '#e4edea' : '#17282a';

  // Si la app no llega a pintarse, se dice en vez de dejar la pantalla vacía.
  var fallo = '';
  addEventListener('error', function (e) { if (!fallo && e.message) fallo = e.message; });
  setTimeout(function () {
    var a = document.getElementById('app');
    if (!a || a.childElementCount) return;
    var d = document.createElement('p');
    d.style.cssText = 'padding:22vh 1.5rem 0;text-align:center;font:600 1.05rem/1.5 sans-serif';
    d.textContent = 'No se ha podido abrir. Actualiza el navegador y vuelve a cargar la página.' + (fallo ? ' Detalle: ' + fallo : '');
    a.appendChild(d);
  }, 12000);
})();
