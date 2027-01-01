import { flushSync, mount, tick, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { studio } from '../lib/studioState.svelte';
import type { ModelInfo, ParamField } from '../lib/types';
import ModelWorkspace from './ModelWorkspace.svelte';

const width: ParamField = { name: 'width', path: 'width', label: 'Width', type: 'float', default: 1, description: '' };
const group = (name: string, children: ParamField[], more: Partial<ParamField> = {}): ParamField => ({
	name,
	path: name,
	label: name,
	type: 'group',
	default: {},
	description: '',
	children,
	...more,
});

let instance: Record<string, unknown>;
const section = (name: string) =>
	[...document.querySelectorAll<HTMLDetailsElement>('details')].find((details) =>
		details.querySelector('summary')?.textContent?.includes(name),
	)!;
const openSections = () => ['Core Parameters', 'Lid', 'Hinge', 'Label'].filter((name) => section(name).open);
const button = () => document.querySelector<HTMLButtonElement>('[aria-label$=" All"]')!;
async function press() {
	button().click();
	flushSync();
	await tick();
}

describe('ModelWorkspace', () => {
	beforeEach(() => {
		studio.activeModelId = 'lib/box';
		studio.activeModel = { id: 'lib/box', library_id: 'lib', parametric: true } as ModelInfo;
		studio.fields = [
			width,
			group('Lid', [
				{ ...width, path: 'Lid.width' },
				{ ...group('Hinge', [{ ...width, path: 'Lid.Hinge.width' }]), path: 'Lid.Hinge' },
			]),
			group('Label', [{ ...width, path: 'Label.width' }], { nullable: true, default: null }),
		];
		studio.params = { width: 1, Lid: { width: 1, Hinge: { width: 1 } }, Label: null };
		instance = mount(ModelWorkspace, { target: document.body });
		flushSync();
	});

	afterEach(async () => {
		await unmount(instance);
		document.body.innerHTML = '';
	});

	it('closes and opens all its sections, but not what is inside them or switched off', async () => {
		expect(openSections()).toEqual(['Core Parameters', 'Lid', 'Hinge']);
		expect(button().getAttribute('aria-label')).toBe('Collapse All');

		await press();
		expect(openSections()).toEqual(['Hinge']);
		expect(button().getAttribute('aria-label')).toBe('Expand All');

		await press();
		expect(openSections()).toEqual(['Core Parameters', 'Lid', 'Hinge']);
	});

	it('shows what a search finds, opened, and then everything as it was', async () => {
		await press();
		section('Hinge').open = false;
		await tick();
		expect(document.querySelector('[aria-label="Search parameters"]')).toBeNull();
		document.querySelector<HTMLButtonElement>('[aria-label="Search"]')!.click();
		await tick();
		const input = document.querySelector<HTMLInputElement>('[aria-label="Search parameters"]')!;
		const search = async (query: string) => {
			input.value = query;
			input.dispatchEvent(new Event('input', { bubbles: true }));
			flushSync();
			await tick();
		};

		await search('hinge width');
		expect([...document.querySelectorAll('summary')].map((summary) => summary.textContent!.trim())).toEqual([
			'Lid',
			'Hinge',
		]);
		expect([section('Lid').open, section('Hinge').open]).toEqual([true, true]);
		expect(document.querySelectorAll('[id="param-Lid.width"]')).toHaveLength(0);

		await search('nothing like it');
		expect(document.body.textContent).toContain('No parameters match your search.');

		input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
		flushSync();
		await tick();
		expect(input.value).toBe('');
		expect(section('Core Parameters').open).toBe(false);
		expect(section('Lid').open).toBe(false);
	});

	it('has nothing to close without a model', () => {
		studio.activeModel = null;
		flushSync();
		expect(button().disabled).toBe(true);
	});
});
