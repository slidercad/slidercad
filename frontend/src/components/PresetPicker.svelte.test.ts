import { flushSync, mount, tick, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Preset } from '../lib/types';
import PresetPicker from './PresetPicker.svelte';

const makePreset = (key: string, label: string): Preset => ({
	key,
	label,
	description: '',
	source: 'library',
	params: {},
});

const SCREW_PRESETS: Preset[] = [
	makePreset('auto', 'Auto'),
	makePreset('m2', 'M2'),
	makePreset('m3', 'M3'),
	makePreset('m4', 'M4'),
];

interface MountedPicker {
	target: HTMLDivElement;
	props: {
		presets: Preset[];
		selectedKey: string;
		preferredKey: string;
		unavailable: Record<string, string>;
	};
	onSelect: ReturnType<typeof vi.fn<(key: string) => void>>;
	instance: Record<string, unknown>;
}

function mountPicker(overrides: Partial<MountedPicker['props']> = {}): MountedPicker {
	const target = document.createElement('div');
	document.body.appendChild(target);
	const onSelect = vi.fn<(key: string) => void>();
	const props = $state({
		presets: overrides.presets ?? SCREW_PRESETS,
		selectedKey: overrides.selectedKey ?? 'm3',
		preferredKey: overrides.preferredKey ?? '',
		unavailable: overrides.unavailable ?? {},
	});
	const instance = mount(PresetPicker, {
		target,
		props: {
			get presets() {
				return props.presets;
			},
			get selectedKey() {
				return props.selectedKey;
			},
			get preferredKey() {
				return props.preferredKey;
			},
			get unavailable() {
				return props.unavailable;
			},
			label: 'Screw preset',
			onSelect,
		},
	});
	flushSync();
	return { target, props, onSelect, instance };
}

function getTrigger(target: HTMLElement): HTMLButtonElement {
	const btn = target.querySelector<HTMLButtonElement>('button[aria-haspopup="listbox"]');
	if (!btn) throw new Error('trigger button not found');
	return btn;
}

function getListbox(): HTMLDivElement | null {
	return document.body.querySelector<HTMLDivElement>('[role="listbox"]');
}

function getToggle(): HTMLButtonElement | null {
	return document.body.querySelector<HTMLButtonElement>('button[aria-expanded]:not([aria-haspopup])');
}

function getActiveOptionLabel(listbox: HTMLElement): string | null {
	const activeId = listbox.getAttribute('aria-activedescendant');
	if (!activeId) return null;
	return document.getElementById(activeId)?.textContent?.trim() ?? null;
}

function dispatchKey(el: HTMLElement, key: string, init: KeyboardEventInit = {}): KeyboardEvent {
	const event = new KeyboardEvent('keydown', {
		key,
		bubbles: true,
		cancelable: true,
		...init,
	});
	el.dispatchEvent(event);
	return event;
}

async function openPicker(target: HTMLElement): Promise<HTMLDivElement> {
	getTrigger(target).click();
	await tick();
	flushSync();
	const listbox = getListbox();
	if (!listbox) throw new Error('listbox did not open');
	return listbox;
}

describe('PresetPicker', () => {
	let mounted: MountedPicker | null = null;

	beforeEach(() => {
		if (!Element.prototype.scrollIntoView) {
			Element.prototype.scrollIntoView = () => {};
		}
	});

	afterEach(() => {
		if (mounted) {
			unmount(mounted.instance);
			mounted.target.remove();
			mounted = null;
		}
		document.body.innerHTML = '';
	});

	it('moves focus directly to the footer toggle on Tab and back on Shift+Tab', async () => {
		mounted = mountPicker({ unavailable: { m2: 'Too small' } });
		const listbox = await openPicker(mounted.target);
		expect(document.activeElement).toBe(listbox);

		const toggle = getToggle();
		expect(toggle).not.toBeNull();

		const tabEvent = dispatchKey(listbox, 'Tab');
		expect(tabEvent.defaultPrevented).toBe(true);
		expect(getListbox()).not.toBeNull();
		expect(document.activeElement).toBe(toggle);

		const shiftTabEvent = dispatchKey(toggle!, 'Tab', { shiftKey: true });
		expect(shiftTabEvent.defaultPrevented).toBe(true);
		expect(getListbox()).not.toBeNull();
		expect(document.activeElement).toBe(listbox);
	});

	it('closes the menu and returns focus to the trigger on Tab when there is no footer toggle', async () => {
		mounted = mountPicker({ unavailable: {} });
		const trigger = getTrigger(mounted.target);
		const listbox = await openPicker(mounted.target);
		expect(getToggle()).toBeNull();

		const tabEvent = dispatchKey(listbox, 'Tab');
		flushSync();
		expect(tabEvent.defaultPrevented).toBe(false);
		expect(getListbox()).toBeNull();
		expect(document.activeElement).toBe(trigger);
	});

	it('keeps listbox focus when clicking the footer toggle with a mouse', async () => {
		mounted = mountPicker({ selectedKey: 'm3', unavailable: { m2: 'Too small' } });
		const trigger = getTrigger(mounted.target);
		const listbox = await openPicker(mounted.target);
		const toggle = getToggle()!;

		const mouseDown = new MouseEvent('mousedown', { bubbles: true, cancelable: true });
		toggle.dispatchEvent(mouseDown);
		expect(mouseDown.defaultPrevented).toBe(true);

		toggle.click();
		await tick();
		flushSync();

		expect(toggle.getAttribute('aria-expanded')).toBe('true');
		expect(document.activeElement).toBe(listbox);

		dispatchKey(listbox, 'Enter');
		flushSync();
		expect(mounted.onSelect).toHaveBeenCalledWith('m3');
		expect(getListbox()).toBeNull();
		expect(document.activeElement).toBe(trigger);
	});

	it('keeps focus on the toggle button when activated via keyboard without mousedown', async () => {
		mounted = mountPicker({ unavailable: { m2: 'Too small' } });
		const listbox = await openPicker(mounted.target);
		const toggle = getToggle()!;

		dispatchKey(listbox, 'Tab');
		expect(document.activeElement).toBe(toggle);

		toggle.click();
		await tick();
		flushSync();

		expect(toggle.getAttribute('aria-expanded')).toBe('true');
		expect(document.activeElement).toBe(toggle);

		dispatchKey(toggle, 'Escape');
		flushSync();
		expect(getListbox()).toBeNull();
		expect(document.activeElement).toBe(getTrigger(mounted.target));
	});

	it('keeps the same preset highlighted when an earlier preset becomes incompatible', async () => {
		mounted = mountPicker({ selectedKey: 'm3', unavailable: {} });
		const listbox = await openPicker(mounted.target);
		expect(getActiveOptionLabel(listbox)).toBe('M3');

		mounted.props.unavailable = { m2: 'Too small' };
		flushSync();

		expect(getActiveOptionLabel(listbox)).toBe('M3');
		dispatchKey(listbox, 'Enter');
		flushSync();
		expect(mounted.onSelect).toHaveBeenCalledTimes(1);
		expect(mounted.onSelect).toHaveBeenCalledWith('m3');
	});

	it('clears the highlight when the highlighted preset becomes incompatible and starts cleanly on arrows', async () => {
		mounted = mountPicker({ selectedKey: 'm2', unavailable: {} });
		const listbox = await openPicker(mounted.target);
		expect(getActiveOptionLabel(listbox)).toBe('M2');

		mounted.props.unavailable = { m2: 'Too small' };
		flushSync();

		expect(listbox.getAttribute('aria-activedescendant')).toBeNull();
		dispatchKey(listbox, 'Enter');
		flushSync();
		expect(mounted.onSelect).not.toHaveBeenCalled();
		expect(getListbox()).not.toBeNull();

		dispatchKey(listbox, 'ArrowDown');
		flushSync();
		expect(getActiveOptionLabel(listbox)).toBe('Auto');
	});

	it('highlights the last compatible preset on ArrowUp from an unhighlighted state', async () => {
		mounted = mountPicker({ selectedKey: 'm2', unavailable: {} });
		const listbox = await openPicker(mounted.target);

		mounted.props.unavailable = { m2: 'Too small' };
		flushSync();
		expect(listbox.getAttribute('aria-activedescendant')).toBeNull();

		dispatchKey(listbox, 'ArrowUp');
		flushSync();
		expect(getActiveOptionLabel(listbox)).toBe('M4');
	});

	it('moves focus back to the listbox before the footer toggle disappears because all presets became compatible', async () => {
		mounted = mountPicker({ selectedKey: 'm3', unavailable: { m2: 'Too small' } });
		const trigger = getTrigger(mounted.target);
		const listbox = await openPicker(mounted.target);
		const toggle = getToggle()!;

		dispatchKey(listbox, 'Tab');
		expect(document.activeElement).toBe(toggle);

		mounted.props.unavailable = {};
		flushSync();

		expect(getToggle()).toBeNull();
		expect(document.activeElement).toBe(listbox);

		dispatchKey(listbox, 'Escape');
		flushSync();
		expect(getListbox()).toBeNull();
		expect(document.activeElement).toBe(trigger);
	});

	it('moves focus back to the listbox before the footer toggle disappears because all presets became incompatible', async () => {
		mounted = mountPicker({ selectedKey: 'm3', unavailable: { m2: 'Too small' } });
		const trigger = getTrigger(mounted.target);
		const listbox = await openPicker(mounted.target);
		const toggle = getToggle()!;

		dispatchKey(listbox, 'Tab');
		expect(document.activeElement).toBe(toggle);

		mounted.props.unavailable = {
			auto: 'No',
			m2: 'No',
			m3: 'No',
			m4: 'No',
		};
		flushSync();

		expect(getToggle()).toBeNull();
		expect(document.body.textContent).toContain('Incompatible');
		expect(document.activeElement).toBe(listbox);

		dispatchKey(listbox, 'Escape');
		flushSync();
		expect(getListbox()).toBeNull();
		expect(document.activeElement).toBe(trigger);
	});

	it('shows the selected preset verification icon on the trigger when verified or annotated', () => {
		const presets: Preset[] = [
			makePreset('plain', 'Plain'),
			{ ...makePreset('ok', 'Verified'), verification: { status: 'verified', note: 'Printed in PLA' } },
			{ ...makePreset('noted', 'Noted'), verification: { status: 'unverified', note: 'Needs test fit' } },
		];
		mounted = mountPicker({ presets, selectedKey: 'plain' });
		const trigger = getTrigger(mounted.target);
		expect(trigger.textContent).not.toContain('(Verified)');
		expect(trigger.textContent).not.toContain('(Unverified)');

		mounted.props.selectedKey = 'ok';
		flushSync();
		expect(trigger.textContent).toContain('(Verified)');

		mounted.props.selectedKey = 'noted';
		flushSync();
		expect(trigger.textContent).toContain('(Unverified)');
	});
});
