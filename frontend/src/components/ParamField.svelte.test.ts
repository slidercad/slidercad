import { flushSync, mount, unmount } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { DynamicState } from '../lib/dynamic';
import type { ComponentPresetBundle, ParamCallout, ParamField as Field, ParamsRecord } from '../lib/types';
import ParamField from './ParamField.svelte';

const HOT: ParamCallout = { severity: 'critical', text: 'Print in PETG' };
const SMALL: ParamCallout = { severity: 'warning', text: 'Fragile below 2 mm' };

const makeField = (overrides: Partial<Field> = {}): Field => ({
	name: 'size',
	path: 'size',
	label: 'Size',
	type: 'float',
	description: '',
	...overrides,
});

const CHILD = makeField({ name: 'd', path: 'size.d', label: 'Diameter', default: 3 });
const makeGroup = (overrides: Partial<Field> = {}): Field =>
	makeField({ type: 'group', children: [CHILD], ...overrides });
const makeSpec = (overrides: Partial<Field> = {}): Field =>
	makeGroup({
		children: [{ ...CHILD, hidden: true }],
		component_id: 'lib/screw',
		component_role: 'spec',
		component_preset: 'm3',
		...overrides,
	});
const SCREWS: Record<string, ComponentPresetBundle> = {
	'lib/screw': {
		id: 'lib/screw',
		name: 'Screw',
		library_id: 'lib',
		defaults: {},
		presets: [{ key: 'm3', label: 'M3', description: '', source: 'library', params: { d: 3 } }],
	},
};

let instance: Record<string, unknown> | undefined;

/** Mounts one field. Returns the answers of the model's functions, which a test may replace. */
function show(field: Field, value: unknown, state: DynamicState = {}): { state: DynamicState } {
	const params: ParamsRecord = { size: value };
	const dynamic = $state({ state });
	instance = mount(ParamField, {
		target: document.body,
		props: {
			field,
			rootParams: params,
			groupParams: params,
			presetDefaults: params,
			components: SCREWS,
			selectedComponentPresets: { size: 'm3' },
			get dynamicState() {
				return dynamic.state;
			},
			onUpdate: () => {},
		},
	});
	flushSync();
	return dynamic;
}

const callouts = () => [...document.querySelectorAll<HTMLElement>('.param-callout')];
const calloutTexts = () => callouts().map((el) => el.querySelector('.param-callout__text')?.textContent);

/** The one element the callout describes. */
function described(): HTMLElement {
	const found = document.querySelectorAll<HTMLElement>('[aria-describedby~="param-size-callout"]');
	expect(found).toHaveLength(1);
	return found[0];
}

/** What a screen reader reads after the element's name. Fails for an ID that is not on the page. */
function descriptionOf(el: HTMLElement): string[] {
	const ids = el.getAttribute('aria-describedby')!.split(' ');
	return ids.map((id) => document.getElementById(id)!.textContent!.replace(/\s+/g, ' ').trim());
}

const isBefore = (a: Element, b: Element) => Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

afterEach(async () => {
	if (instance) await unmount(instance);
	instance = undefined;
	document.body.replaceChildren();
});

describe('ParamField callouts', () => {
	it.each<[string, Partial<Field>, unknown, string]>([
		['float', { type: 'float' }, 2, 'input'],
		['bool', { type: 'bool' }, true, 'input[type="checkbox"]'],
		['nullable bool', { type: 'bool', nullable: true }, null, '[role="group"]'],
		['enum', { type: 'enum', choices: ['a', 'b'] }, 'a', 'select'],
		['str', { type: 'str' }, 'hi', 'input[type="text"]'],
		['list', { type: 'list', item: makeField({ name: 'item', path: 'item' }) }, [], '[role="group"]'],
	])('shows under a %s control and describes it', async (_, overrides, value, control) => {
		show(makeField({ ...overrides, callout: HOT }), value);
		const [callout] = callouts();
		expect(calloutTexts()).toEqual(['Print in PETG']);
		expect(callout.dataset.severity).toBe('critical');
		expect(described().matches(control)).toBe(true);
		expect(isBefore(described(), callout)).toBe(true);
		expect(descriptionOf(described())).toEqual(['Critical: Print in PETG']);
		// The control and its callout are one item of the group they are in.
		expect(document.body.children).toHaveLength(1);

		await unmount(instance!);
		show(makeField({ ...overrides, callout: HOT, description: 'How big' }), value);
		expect(descriptionOf(described())).toEqual(['How big', 'Critical: Print in PETG']);
	});

	it('shows the callouts of the fields of a list item', () => {
		const hole = makeField({ name: 'd', path: 'd', label: 'Diameter', callout: SMALL });
		const item = makeField({ name: 'item', path: 'item', type: 'group', children: [hole] });
		show(makeField({ type: 'list', item }), [{ d: 1 }]);
		expect(calloutTexts()).toEqual(['Fragile below 2 mm']);
		expect(callouts()[0].id).toBe('param-size.0.d-callout');
	});

	it("follows the model's answer, and goes when there is none", () => {
		const dynamic = show(makeField({ dynamic: ['callout'] }), 1);
		expect(callouts()).toEqual([]);
		expect(document.querySelector('[aria-describedby]')).toBeNull();

		dynamic.state = { size: { callout: SMALL } };
		flushSync();
		expect(calloutTexts()).toEqual(['Fragile below 2 mm']);
		expect(descriptionOf(described())).toEqual(['Warning: Fragile below 2 mm']);

		dynamic.state = { size: { callout: HOT } };
		flushSync();
		expect(calloutTexts()).toEqual(['Print in PETG']);

		dynamic.state = {};
		flushSync();
		expect(callouts()).toEqual([]);
		expect(document.querySelector('[aria-describedby]')).toBeNull();
	});

	it('shows above a limit notice and the errors of functions that failed', () => {
		show(makeField({ callout: SMALL, dynamic: ['max', 'when'] }), 9, {
			size: { max: 5, errors: { when: 'boom' } },
		});
		const notices = [...document.querySelectorAll('.hint--warning')];
		expect(notices.map((n) => n.textContent)).toEqual([
			'Above the set max of 5',
			'Could not work out whether to show this: boom',
		]);
		expect(isBefore(callouts()[0], notices[0])).toBe(true);
	});

	it.each([
		['a field', makeField(), 1],
		['a group', makeGroup(), { d: 3 }],
		['a spec', makeSpec(), { d: 3 }],
	])('says when the callout function of %s failed', (_, field, value) => {
		show({ ...field, dynamic: ['callout'] }, value, { size: { errors: { callout: 'KeyError' } } });
		expect(callouts()).toEqual([]);
		expect(document.querySelector('.hint--warning')?.textContent).toBe('Could not work out the callout: KeyError');
	});
});

describe('ParamGroupField callouts', () => {
	it('shows a group callout at the top of its body and describes its header', () => {
		show(makeGroup({ callout: HOT, description: 'The hole' }), { d: 3 });
		expect(document.querySelector('.param-group__body')?.firstElementChild).toBe(callouts()[0]);
		expect(described().tagName).toBe('SUMMARY');
		expect(descriptionOf(described())).toEqual(['The hole', 'Critical: Print in PETG']);
	});

	it('shows a group that has a callout and nothing else', () => {
		const empty = makeGroup({ children: [], dynamic: ['callout'] });
		const dynamic = show(empty, {}, { size: { callout: SMALL } });
		expect(described().getAttribute('role')).toBe('group');
		expect(described().getAttribute('aria-label')).toBe('Size');
		expect(calloutTexts()).toEqual(['Fragile below 2 mm']);

		dynamic.state = {};
		flushSync();
		expect(document.querySelector('.param-group')).toBeNull();
	});

	it('shows a spec callout under its preset picker', () => {
		show(makeSpec({ callout: HOT, description: 'The screw' }), { d: 3 });
		expect(described().getAttribute('role')).toBe('group');
		expect(descriptionOf(described())).toEqual(['The screw', 'Critical: Print in PETG']);
		const picker = document.querySelector('[aria-haspopup="listbox"]')!;
		expect(isBefore(picker, callouts()[0])).toBe(true);
	});

	it('shows a spec callout while the spec is off', () => {
		show(makeSpec({ callout: HOT, nullable: true }), null);
		expect(document.querySelector('[aria-haspopup="listbox"]')).toBeNull();
		expect(calloutTexts()).toEqual(['Print in PETG']);
	});

	it.each([
		['group', makeGroup()],
		['spec', makeSpec()],
	])("follows the model's answer for a %s, and goes when there is none", (_, field) => {
		const dynamic = show({ ...field, dynamic: ['callout'] }, { d: 3 }, { size: { callout: SMALL } });
		expect(calloutTexts()).toEqual(['Fragile below 2 mm']);
		expect(descriptionOf(described())).toEqual(['Warning: Fragile below 2 mm']);

		dynamic.state = { size: { callout: HOT } };
		flushSync();
		expect(calloutTexts()).toEqual(['Print in PETG']);

		dynamic.state = {};
		flushSync();
		expect(callouts()).toEqual([]);
		expect(document.querySelector('[aria-describedby]')).toBeNull();
	});
});

describe('ParamField variable reset & list exclusion', () => {
	it('shows ResetButton when variable link differs from preset even with the same value and calls onResetField', () => {
		const onResetField = vi.fn();
		instance = mount(ParamField, {
			target: document.body,
			props: {
				field: makeField({ path: 'size', name: 'size', label: 'Size', type: 'float' }),
				rootParams: { size: 3 },
				groupParams: { size: 3 },
				presetDefaults: { size: 3 },
				paramLinks: { size: 'gap' },
				presetLinks: {},
				onUpdate: () => {},
				onResetField,
			},
		});
		flushSync();

		const resetBtn = document.querySelector<HTMLButtonElement>('button[aria-label^="Reset Size"]');
		expect(resetBtn).not.toBeNull();
		resetBtn!.click();
		expect(onResetField).toHaveBeenCalledWith('size', 3, undefined);
	});

	it('passes preset value and link when resetting a top-level linked field', () => {
		const onResetField = vi.fn();
		instance = mount(ParamField, {
			target: document.body,
			props: {
				field: makeField({ path: 'size', name: 'size', label: 'Size', type: 'float' }),
				rootParams: { size: 20 },
				groupParams: { size: 20 },
				presetDefaults: { size: 12 },
				paramLinks: {},
				presetLinks: { size: 'gap' },
				onUpdate: () => {},
				onResetField,
			},
		});
		flushSync();

		const resetBtn = document.querySelector<HTMLButtonElement>('button[aria-label^="Reset Size"]');
		expect(resetBtn).not.toBeNull();
		resetBtn!.click();
		expect(onResetField).toHaveBeenCalledWith('size', 12, 'gap');
	});

	it.each([undefined, 'parts/d'])('resets a field to the picked component value and link %s', (link) => {
		const onResetField = vi.fn();
		const tabSize = makeField({ name: 'size', path: 'tab.size', label: 'Tab Size', default: 10 });
		const tabGroup = makeGroup({
			name: 'tab',
			path: 'tab',
			label: 'Tab',
			component_id: 'lib/tab',
			component_preset: 'base',
			children: [tabSize],
		});
		const components: Record<string, ComponentPresetBundle> = {
			'lib/tab': {
				id: 'lib/tab',
				name: 'Tab',
				library_id: 'lib',
				defaults: { size: 10 },
				presets: [
					{
						key: 'base',
						label: 'Base',
						description: '',
						source: 'base',
						params: { size: 10 },
						resolved_params: { size: 10 },
					},
					{
						key: 'heavy',
						label: 'Heavy',
						description: '',
						source: 'library',
						params: { size: 16 },
						resolved_params: { size: 16 },
						resolved_links: link ? { size: link } : {},
					},
				],
			},
		};
		instance = mount(ParamField, {
			target: document.body,
			props: {
				field: tabGroup,
				rootParams: { tab: { size: 22 } },
				groupParams: { tab: { size: 22 } },
				// Model preset overrides tab.size to 11 with a model-level link.
				presetDefaults: { tab: { size: 11 } },
				components,
				selectedComponentPresets: { tab: 'heavy' },
				presetComponentPresets: { tab: 'base' },
				paramLinks: { 'tab.size': 'live_var' },
				presetLinks: { 'tab.size': 'model_var' },
				onUpdate: () => {},
				onResetField,
			},
		});
		flushSync();

		const resetBtn = document.querySelector<HTMLButtonElement>('button[aria-label^="Reset Tab Size to "]');
		expect(resetBtn).not.toBeNull();
		resetBtn!.click();
		expect(onResetField).toHaveBeenCalledWith('tab.size', 16, link);
	});

	it('resets a nullable field in an off-by-default group cleanly to null rather than undefined', async () => {
		const onResetField = vi.fn();
		const noteField = makeField({
			name: 'note',
			path: 'extra.note',
			label: 'Note',
			type: 'str',
			nullable: true,
		});
		instance = mount(ParamField, {
			target: document.body,
			props: {
				field: noteField,
				rootParams: { extra: { note: null } },
				groupParams: { note: null },
				presetDefaults: { extra: null },
				onUpdate: () => {},
				onResetField,
			},
		});
		flushSync();
		expect(document.querySelector('button[aria-label^="Reset Note"]')).toBeNull();

		await unmount(instance);
		instance = mount(ParamField, {
			target: document.body,
			props: {
				field: noteField,
				rootParams: { extra: { note: 'custom' } },
				groupParams: { note: 'custom' },
				presetDefaults: { extra: null },
				onUpdate: () => {},
				onResetField,
			},
		});
		flushSync();
		const resetBtn = document.querySelector<HTMLButtonElement>('button[aria-label^="Reset Note"]');
		expect(resetBtn).not.toBeNull();
		resetBtn!.click();
		expect(onResetField).toHaveBeenCalledWith('extra.note', null, undefined);
	});

	it('does not offer variable link menu on list items', () => {
		const item = makeField({ name: 'item', path: 'item', label: 'Item', type: 'float' });
		instance = mount(ParamField, {
			target: document.body,
			props: {
				field: makeField({ type: 'list', item }),
				rootParams: { size: [5] },
				groupParams: { size: [5] },
				presetDefaults: { size: [5] },
				variables: [{ name: 'gap', value: 5, scope: 'global', library_id: '', used_by: [] }],
				onUpdate: () => {},
				onLinkVariable: () => null,
			},
		});
		flushSync();

		expect(document.querySelector('[aria-label^="Variable link for"]')).toBeNull();
	});
});
