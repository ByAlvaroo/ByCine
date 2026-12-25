(function () {
  var t = null;
  try { t = localStorage.getItem('tema'); } catch (e) {}
  if (t !== 'claro' && t !== 'oscuro') t = 'oscuro';
  document.documentElement.dataset.tema = t;
  var m = document.querySelector('meta[name=theme-color]');
  if (m) m.content = t === 'claro' ? '#e4edea' : '#17282a';
})();
