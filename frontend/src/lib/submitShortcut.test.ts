import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { submitOnCtrlEnter } from './submitShortcut';

const onsubmit = vi.fn((event: SubmitEvent) => event.preventDefault());

function press(init: KeyboardEventInit): KeyboardEvent {
	const event = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true, ...init });
	document.querySelector('textarea')!.dispatchEvent(event);
	return event;
}

beforeEach(() => {
	onsubmit.mockClear();
	// The submit button is outside its form, as it is in a dialog's footer.
	document.body.innerHTML = `
		<form id="f"><textarea></textarea><button type="button">Pick</button></form>
		<button type="button">Cancel</button>
		<button type="submit" form="f">Save</button>`;
	document.querySelector('form')!.addEventListener('submit', onsubmit);
	document
		.querySelector('textarea')!
		.addEventListener('keydown', (e) =>
			submitOnCtrlEnter(e as KeyboardEvent & { currentTarget: HTMLTextAreaElement }),
		);
});

afterEach(() => {
	document.body.innerHTML = '';
});

it.each([{ ctrlKey: true }, { metaKey: true }])('submits the form on %o', (keys) => {
	expect(press(keys).defaultPrevented).toBe(true);
	expect(onsubmit).toHaveBeenCalledOnce();
	expect((onsubmit.mock.calls[0][0].submitter as HTMLButtonElement).textContent).toBe('Save');
});

it.each([{}, { shiftKey: true }, { ctrlKey: true, shiftKey: true }, { ctrlKey: true, altKey: true }])(
	'leaves %o to the text box',
	(keys) => {
		expect(press(keys).defaultPrevented).toBe(false);
		expect(onsubmit).not.toHaveBeenCalled();
	},
);

it('does nothing while the main button is disabled', () => {
	document.querySelector<HTMLButtonElement>('button[type=submit]')!.disabled = true;
	expect(press({ ctrlKey: true }).defaultPrevented).toBe(true);
	expect(onsubmit).not.toHaveBeenCalled();
});

it('submits once while the keys are held down', () => {
	press({ ctrlKey: true });
	press({ ctrlKey: true, repeat: true });
	expect(onsubmit).toHaveBeenCalledOnce();
});
