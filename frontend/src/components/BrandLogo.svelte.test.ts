import { mount, unmount } from 'svelte';
import { afterEach, describe, expect, it } from 'vitest';
import BrandLogo from './BrandLogo.svelte';

describe('BrandLogo', () => {
	let logo: Record<string, unknown>;

	afterEach(async () => {
		await unmount(logo);
	});

	it.each([
		{ size: 'large', dev: true },
		{ size: 'large', dev: false },
		{ size: 'compact', dev: true },
		{ size: 'compact', dev: false },
	] as const)('shows the $size logo with dev=$dev', ({ size, dev }) => {
		logo = mount(BrandLogo, { target: document.body, props: { size, dev, class: 'mx-auto' } });
		const root = document.querySelector('.wordmark')!;
		expect(root.classList.contains('wordmark--dev')).toBe(dev);
		expect(root.classList.contains('wordmark--compact')).toBe(size === 'compact');
		expect(root.classList.contains('mx-auto')).toBe(true);
		expect(root.getAttribute('aria-label')).toBe('SliderCAD');
	});
});
