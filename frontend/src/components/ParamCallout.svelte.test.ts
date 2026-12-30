import { flushSync, mount, unmount } from 'svelte';
import { afterEach, describe, expect, it } from 'vitest';
import type { CalloutSeverity } from '../lib/types';
import ParamCallout from './ParamCallout.svelte';

describe('ParamCallout', () => {
	let instance: Record<string, unknown> | undefined;

	afterEach(async () => {
		if (instance) await unmount(instance);
		instance = undefined;
		document.body.replaceChildren();
	});

	it.each<[CalloutSeverity, string]>([
		['info', 'Note'],
		['warning', 'Warning'],
		['critical', 'Critical'],
	])('shows an %s callout and names its severity in words', (severity, label) => {
		instance = mount(ParamCallout, {
			target: document.body,
			props: { callout: { severity, text: 'Needs an M3 insert' }, id: 'note', class: 'extra' },
		});
		flushSync();

		const el = document.getElementById('note')!;
		expect([...el.classList]).toEqual(['param-callout', `param-callout--${severity}`, 'extra']);
		expect(el.dataset.severity).toBe(severity);
		expect(el.querySelector('svg.param-callout__icon')?.getAttribute('aria-hidden')).toBe('true');
		expect(el.querySelector('.sr-only')?.textContent?.trim()).toBe(`${label}:`);
		expect(el.querySelector('.param-callout__text')?.textContent).toBe('Needs an M3 insert');
	});
});
