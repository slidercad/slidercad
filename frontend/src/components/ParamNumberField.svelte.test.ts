import { flushSync, mount, unmount } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setParamByPath } from '../lib/params';
import type { ParamField as Field, ParamsRecord, ParamUpdateMode } from '../lib/types';
import ParamField from './ParamField.svelte';

// Mounted through ParamField, which works out the limits and shows the notice about them.

const NOT_A_NUMBER = 'Enter a number or a calculation';
const UNITS = 'Length units are only supported on mm fields';

function makeField(extra: Partial<Field> = {}): Field {
	return {
		name: 'width',
		path: 'width',
		label: 'Width',
		type: 'float',
		description: '',
		unit: 'mm',
		min: 0,
		max: 100,
		step: 0.5,
		...extra,
	};
}

let cleanup: (() => void) | null = null;

afterEach(() => {
	cleanup?.();
	cleanup = null;
});

function mountField(extra: Partial<Field> = {}, value: number | null = 10, inSpec = false) {
	const target = document.createElement('div');
	document.body.appendChild(target);
	const state = $state({ field: makeField(extra), params: { width: value } as ParamsRecord });
	const onUpdate = vi.fn((path: string, next: unknown, _mode?: ParamUpdateMode) => {
		state.params = setParamByPath(state.params, path, next);
	});
	const instance = mount(ParamField, {
		target,
		props: {
			get field() {
				return state.field;
			},
			get rootParams() {
				return state.params;
			},
			get groupParams() {
				return state.params;
			},
			presetDefaults: { width: value },
			inSpec,
			onUpdate,
		},
	});
	cleanup = () => {
		void unmount(instance);
		target.remove();
	};
	flushSync();

	const input = target.querySelector<HTMLInputElement>('input[type="text"]')!;
	const slider = () => target.querySelector<HTMLInputElement>('input[type="range"]')!;
	return {
		target,
		state,
		onUpdate,
		input,
		slider,
		type(text: string) {
			input.focus();
			input.value = text;
			input.dispatchEvent(new Event('input', { bubbles: true }));
			flushSync();
		},
		press(key: string): KeyboardEvent {
			const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
			input.dispatchEvent(event);
			flushSync();
			return event;
		},
		blur() {
			input.blur();
			flushSync();
		},
		click(label: string) {
			target.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!.click();
			flushSync();
		},
		error: () => target.querySelector('[role="alert"]')?.textContent ?? null,
	};
}

type Mounted = ReturnType<typeof mountField>;

function expectError(field: Mounted, typed: string, message: string) {
	expect(field.input.value).toBe(typed);
	expect(field.error()).toBe(message);
	expect(field.input.getAttribute('aria-invalid')).toBe('true');
	expect(field.input.classList.contains('input-error')).toBe(true);
	expect(field.input.getAttribute('aria-describedby')).toContain('param-width-error');
	expect(field.target.querySelector('[id="param-width-error"]')).not.toBeNull();
}

function expectSettled(field: Mounted, shown: string) {
	expect(field.input.value).toBe(shown);
	expect(field.error()).toBeNull();
	expect(field.input.hasAttribute('aria-invalid')).toBe(false);
	expect(field.input.classList.contains('input-error')).toBe(false);
	expect(field.input.hasAttribute('aria-describedby')).toBe(false);
}

describe('ParamNumberField', () => {
	it.each([
		['42 * 2 - 0.3', 83.7],
		['3/4 in', 19.05],
		['1.4"', 35.56],
	])('works out %s once, on Enter or on blur, without snapping to the step', (typed, expected) => {
		for (const settle of ['Enter', 'blur']) {
			const field = mountField();
			field.type(typed);
			expect(field.onUpdate).not.toHaveBeenCalled();
			if (settle === 'Enter') field.press('Enter');
			else field.blur();
			expect(document.activeElement).not.toBe(field.input);
			expect(field.onUpdate.mock.calls).toEqual([['width', expected, 'immediate']]);
			expectSettled(field, String(expected));
			cleanup?.();
			cleanup = null;
		}
	});

	it('rebuilds on Enter with nothing changed, but not on blur', () => {
		const field = mountField({}, 0.1 + 0.2);
		field.input.focus();
		field.blur();
		expect(field.onUpdate).not.toHaveBeenCalled();
		field.input.focus();
		field.press('Enter');
		expect(field.onUpdate.mock.calls).toEqual([['width', 0.1 + 0.2, 'immediate']]);
	});

	it.each([undefined, '°', 'U'])('refuses inches on a field in %s', (unit) => {
		const field = mountField({ unit });
		field.type('1.5"');
		field.press('Enter');
		expectError(field, '1.5"', UNITS);
		expect(field.onUpdate).not.toHaveBeenCalled();
	});

	it.each([
		['150', 150, 'max', '150', 'Above the set max of 100 mm — the model may not work as expected'],
		['-5', -5, 'min', '-5', 'Below the set min of 0 mm — the model may not work as expected'],
	] as const)('keeps %s, past a fixed limit, with a notice', (typed, expected, limit, reach, notice) => {
		const field = mountField();
		field.type(typed);
		field.press('Enter');
		expect(field.onUpdate).toHaveBeenCalledExactlyOnceWith('width', expected, 'immediate');
		expectSettled(field, typed);
		expect(field.slider().getAttribute(limit)).toBe(reach);
		expect(field.target.querySelector('.hint--warning')?.textContent).toBe(notice);
	});

	it.each([
		['float', 'abc', NOT_A_NUMBER],
		['float', '10 / 0', 'Cannot divide by zero'],
		['float', '', 'Enter a number'],
		['int', '3.5', 'Enter a whole number'],
		['int', '3 / 2', 'Enter a whole number'],
	] as const)('keeps invalid text in a %s field: %j', (type, typed, message) => {
		const field = mountField({ type });
		field.type(typed);
		field.press('Enter');
		expectError(field, typed, message);
		expect(document.activeElement).toBe(field.input);

		field.blur();
		expectError(field, typed, message);
		expect(field.onUpdate).not.toHaveBeenCalled();

		field.input.focus();
		const escape = field.press('Escape');
		expect(escape.defaultPrevented).toBe(true);
		expectSettled(field, '10');
		expect(document.activeElement).toBe(field.input);
		field.press('Escape');
		expect(document.activeElement).not.toBe(field.input);
		expect(field.onUpdate).not.toHaveBeenCalled();
	});

	it('drops the error as soon as the text changes', () => {
		const field = mountField();
		field.type('abc');
		field.press('Enter');
		field.type('12');
		expectSettled(field, '12');
	});

	it.each(['Enter', 'blur'])('sets an emptied optional field to null on %s', (settle) => {
		const field = mountField({ nullable: true });
		field.type('');
		if (settle === 'Enter') field.press('Enter');
		else field.blur();
		expect(field.onUpdate.mock.calls).toEqual([['width', null, 'immediate']]);
		expectSettled(field, '');
	});

	it('leaves a required spec value that is not set alone', () => {
		const field = mountField({}, null, true);
		field.input.focus();
		field.press('Enter');
		field.type('  ');
		field.blur();
		expectSettled(field, '');
		expect(field.onUpdate).not.toHaveBeenCalled();
	});

	it('steps with the arrow keys, but not while something is being typed', () => {
		const field = mountField();
		field.input.focus();
		expect(field.press('ArrowUp').defaultPrevented).toBe(true);
		expectSettled(field, '10.5');
		field.press('ArrowDown');
		expectSettled(field, '10');
		field.onUpdate.mockClear();

		field.type('10 +');
		expect(field.press('ArrowUp').defaultPrevented).toBe(false);
		expect(field.input.value).toBe('10 +');
		expect(field.onUpdate).not.toHaveBeenCalled();
	});

	it('drops invalid text when the value is stepped, dragged, cleared or set elsewhere', () => {
		const field = mountField({ nullable: true });
		const makeInvalid = () => {
			field.type('abc');
			field.blur();
			expectError(field, 'abc', NOT_A_NUMBER);
		};

		makeInvalid();
		field.click('Increase Width');
		expectSettled(field, '10.5');

		makeInvalid();
		field.slider().value = '20';
		field.slider().dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		expectSettled(field, '20');

		makeInvalid();
		field.state.params = { width: 30 };
		flushSync();
		expectSettled(field, '30');

		makeInvalid();
		field.click('Reset Width to Auto');
		expectSettled(field, '');
	});

	it('drops invalid text when a step at a limit leaves the value as it was', () => {
		const field = mountField({}, 100);
		field.type('abc');
		field.blur();
		field.click('Increase Width');
		expectSettled(field, '100');
	});

	it('keeps what is being typed when the same field is loaded again, but not for another field', () => {
		const field = mountField();
		field.type('10 +');
		field.state.field = makeField();
		flushSync();
		expect(field.input.value).toBe('10 +');

		field.state.params = { width: 10, height: 10 };
		field.state.field = makeField({ path: 'height' });
		flushSync();
		expect(field.input.value).toBe('10');
	});
});

describe('ParamField', () => {
	it("gives no limit notice for a list, whose limits are its items'", () => {
		const field = mountField({ type: 'list', item: makeField({ min: undefined, max: undefined }) });
		field.state.params = { width: [150] };
		flushSync();
		expect(field.target.querySelector('.hint--warning')).toBeNull();
	});
});
