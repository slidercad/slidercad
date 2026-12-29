import { afterEach, describe, expect, it } from 'vitest';
import { missingThemeVars, REQUIRED_THEME_VARS } from './contrastMeasure';

function themed(names: readonly string[]): HTMLElement {
	const element = document.createElement('div');
	for (const name of names) element.style.setProperty(name, '#123456');
	document.body.appendChild(element);
	return element;
}

describe('missingThemeVars', () => {
	afterEach(() => {
		document.body.innerHTML = '';
	});

	it('is empty when the theme sets every variable', () => {
		expect(missingThemeVars(themed(REQUIRED_THEME_VARS))).toEqual([]);
	});

	it('names the variables that have no value', () => {
		const set = REQUIRED_THEME_VARS.filter((name) => name !== '--color-base-200' && name !== '--color-primary');
		expect(missingThemeVars(themed(set))).toEqual(['--color-base-200', '--color-primary']);
		expect(missingThemeVars(themed([]))).toEqual([...REQUIRED_THEME_VARS]);
	});
});
