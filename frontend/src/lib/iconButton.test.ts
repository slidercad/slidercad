import { describe, expect, it } from 'vitest';
import { iconButtonClass } from './iconButton';

describe('iconButtonClass', () => {
	it('defaults to an xs ghost square button', () => {
		const cls = iconButtonClass();
		expect(cls).toContain('btn btn-square btn-ghost');
		expect(cls).toContain('btn-xs');
		expect(cls).not.toContain('hover:bg-error');
	});

	it('sizes title bar buttons and their icons from tokens', () => {
		const cls = iconButtonClass({ size: 'titlebar' });
		expect(cls).toContain('size-(--icon-button-titlebar-size)');
		expect(cls).toContain('[&_svg]:size-(--icon-button-titlebar-icon-size)');
		expect(cls).not.toContain('btn-xs');
	});

	it('gives header buttons a larger glyph in the same button', () => {
		const cls = iconButtonClass({ size: 'header' });
		expect(cls).toContain('btn-xs');
		expect(cls).toContain('[&_svg]:size-(--icon-button-header-icon-size)');
	});

	it('adds the danger and quiet treatments only when asked', () => {
		expect(iconButtonClass({ danger: true })).toContain('hover:bg-(--icon-button-danger-hover-bg)');
		expect(iconButtonClass({ quiet: true })).toContain('opacity-(--icon-button-quiet-opacity)');
	});
});
