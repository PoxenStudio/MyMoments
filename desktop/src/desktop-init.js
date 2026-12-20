(function () {
  if (window.__mymomentsDesktopInit) return;
  window.__mymomentsDesktopInit = true;

  try {
    if ('serviceWorker' in navigator) {
      navigator.serviceWorker
        .getRegistrations()
        .then(function (items) {
          items.forEach(function (item) {
            item.unregister().catch(function () {});
          });
        })
        .catch(function () {});
    }
    if (window.caches && typeof window.caches.keys === 'function') {
      window.caches
        .keys()
        .then(function (keys) {
          keys.forEach(function (key) {
            window.caches.delete(key).catch(function () {});
          });
        })
        .catch(function () {});
    }
  } catch (_) {}

  window.addEventListener('keydown', function (event) {
    var key = String(event.key || '').toLowerCase();
    if (event.key === 'F5' || ((event.metaKey || event.ctrlKey) && key === 'r')) {
      event.preventDefault();
      window.location.reload();
      return;
    }
    if (event.altKey && event.key === 'ArrowLeft') {
      event.preventDefault();
      window.history.back();
      return;
    }
    if (event.altKey && event.key === 'ArrowRight') {
      event.preventDefault();
      window.history.forward();
    }
  });
})();
