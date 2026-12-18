import { describe, expect, it } from 'vitest';
import { scrollOffset } from './scrollOffset';

function scrollTo(node: HTMLElement, top: number): string {
	node.scrollTop = top;
	node.dispatchEvent(new Event('scroll'));
	return node.style.getPropertyValue('--scroll-offset');
}

describe('scrollOffset', () => {
	it('follows the scroll position up to its limit and back', () => {
		const node = document.createElement('div');
		scrollOffset(node);
		expect(node.style.getPropertyValue('--scroll-offset')).toBe('0px');
		expect(scrollTo(node, 10)).toBe('10px');
		expect(scrollTo(node, 500)).toBe('64px');
		expect(scrollTo(node, 0)).toBe('0px');
	});

	it('stops following once detached', () => {
		const node = document.createElement('div');
		const detach = scrollOffset(node);
		detach();
		expect(scrollTo(node, 10)).toBe('0px');
	});
});
