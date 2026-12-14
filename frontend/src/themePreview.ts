import { mount } from 'svelte';
import './styles.css';
import ThemeGallery from './components/ThemeGallery.svelte';

// Dev-only page (theme-preview.html): not an input of the production build.
const target = document.getElementById('app');
if (!target) {
	throw new Error('Root #app element not found');
}
mount(ThemeGallery, { target });
