(function () {
  try {
    var saved = localStorage.getItem('slidercad-theme');
    if (saved) {
      document.documentElement.setAttribute('data-theme', saved);
    }
  } catch (_e) {
    // ignore storage access errors
  }
})();
