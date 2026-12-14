import { mount } from 'svelte';
import './styles.css';
import { remeasureThemeSamples } from './lib/themeSampleReport.svelte';
import ThemeGallery from './components/ThemeGallery.svelte';

// Dev-only page (theme-preview.html): not an input of the production build.
const target = document.getElementById('app');
if (!target) {
	throw new Error('Root #app element not found');
}
mount(ThemeGallery, { target });

// A hot-reloaded stylesheet changes the colours under samples that already measured them.
import.meta.hot?.on('vite:afterUpdate', remeasureThemeSamples);
