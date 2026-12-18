(function () {
	try {
		var root = document.documentElement;
		var saved = localStorage.getItem('slidercad-theme');
		// Mirrors normalizeTheme in src/lib/themes.ts, which this script runs before and cannot import.
		if (['slider-dark', 'slider-gray', 'slider-light'].indexOf(saved) >= 0) {
			root.setAttribute('data-theme', saved);
		}
		// Written by applyAccentColors in src/lib/accentColorsDom.ts, for the theme saved above.
		var accents = JSON.parse(localStorage.getItem('slidercad-accent-variables') || '{}');
		for (var name in accents) root.style.setProperty(name, accents[name]);
	} catch (_e) {
		// ignore storage access errors
	}
})();
