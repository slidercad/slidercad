import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi } from '../lib/testing/studio';
import ReferenceMenu from './ReferenceMenu.svelte';

const BAR = { id: '/lug/Bar', name: 'Steel bar', color: '#112233', alpha: 0.25 };
const MAGNET = { id: '/lug/Magnet', name: 'Magnet', color: '#445566', alpha: 1 };

describe('ReferenceMenu', () => {
	let menu: Record<string, unknown> | undefined;

	const button = (name: string) => document.querySelector<HTMLButtonElement>(`button[aria-label="${name}"]`)!;
	const popup = () => document.querySelector<HTMLElement>('[role="dialog"]');
	const parts = () => popup()!.querySelector('[role="group"][aria-label="Parts"]');
	/** A slider by the start of its label, and the value shown beside it. */
	const slider = (label: string) => {
		const labelEl = [...popup()!.querySelectorAll('label')].find((each) => each.textContent!.trim() === label)!;
		return {
			input: document.getElementById(labelEl.htmlFor) as HTMLInputElement,
			readout: labelEl.nextElementSibling!.textContent!.trim(),
		};
	};

	function click(el: HTMLElement) {
		el.click();
		flushSync();
	}

	function slide(label: string, value: number) {
		const { input } = slider(label);
		input.value = String(value);
		input.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
	}

	async function open(shapes: (typeof BAR)[]) {
		mockApi.getModel.mockResolvedValue(makeDetail(makeModel('lib/lug', { has_preview: true }), 20));
		mockApi.renderModel.mockResolvedValue({
			ok: true,
			shapes: { id: '/lug', parts: shapes },
			reference_part_ids: shapes.map(({ id }) => id),
		});
		await studio.selectModel('lib/lug');
		menu = mount(ReferenceMenu, { target: document.body });
		flushSync();
	}

	beforeEach(() => {
		studio.showReference = true;
	});

	afterEach(async () => {
		if (menu) await unmount(menu);
		menu = undefined;
		studio.resetReferenceDisplay();
		studio.clearActiveModel();
		document.body.innerHTML = '';
		vi.clearAllMocks();
	});

	it('hides and shows with the eye, without opening the options', async () => {
		await open([BAR]);
		expect(button('Hide reference geometry').getAttribute('aria-pressed')).toBe('true');
		click(button('Hide reference geometry'));
		expect(studio.showReference).toBe(false);
		expect(popup()).toBeNull();
		expect(button('Show reference geometry').getAttribute('aria-pressed')).toBe('false');
		click(button('Show reference geometry'));
		expect(studio.showReference).toBe(true);
	});

	it('opens the options beside the eye, which leaves them open', async () => {
		await open([BAR]);
		const trigger = button('Reference display options');
		click(trigger);
		expect(trigger.getAttribute('aria-expanded')).toBe('true');
		expect(popup()).not.toBeNull();
		// One part needs no list of its own.
		expect(parts()).toBeNull();
		click(button('Hide reference geometry'));
		expect(popup()).not.toBeNull();
		expect(slider('Opacity').input.disabled).toBe(true);
		click(trigger);
		expect(popup()).toBeNull();
	});

	it('closes with Escape, which the 3D view then leaves alone', async () => {
		await open([BAR]);
		click(button('Reference display options'));
		const escape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
		document.body.dispatchEvent(escape);
		flushSync();
		expect(popup()).toBeNull();
		expect(escape.defaultPrevented).toBe(true);
	});

	it('sets the opacity of one part or all of them, and resets both', async () => {
		await open([BAR, MAGNET]);
		click(button('Reference display options'));
		expect(parts()!.querySelectorAll('input[type="range"]')).toHaveLength(2);
		expect(slider('Opacity').readout).toBe('25–100%');
		expect(slider('Steel bar').readout).toBe('25%');

		slide('Magnet', 0.6);
		expect(slider('Magnet').readout).toBe('60%');
		expect(slider('Steel bar').readout).toBe('25%');
		expect(slider('Opacity').readout).toBe('25–60%');

		slide('Opacity', 0.4);
		expect(slider('Magnet').readout).toBe('40%');
		expect(slider('Steel bar').readout).toBe('40%');

		click([...popup()!.querySelectorAll('button')].find((each) => each.textContent!.trim() === 'Reset')!);
		expect(slider('Magnet').readout).toBe('100%');
		expect(slider('Steel bar').readout).toBe('25%');
	});
});
