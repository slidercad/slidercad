(function () {
	try {
		var saved = localStorage.getItem('slidercad-theme');
		// Mirrors normalizeTheme in src/lib/themes.ts, which this script runs before and cannot import.
		if (['slider', 'slider-dark-gray', 'slider-light-gray', 'slider-light'].indexOf(saved) >= 0) {
			document.documentElement.setAttribute('data-theme', saved);
		}
	} catch (_e) {
		// ignore storage access errors
	}
})();
