/**
 * Ctrl+Enter, or Cmd+Enter on a Mac, in a multi-line text box presses the main button of its form, as
 * Enter alone starts a new line there. It does nothing while that button is disabled.
 */
export function submitOnCtrlEnter(event: KeyboardEvent & { currentTarget: HTMLTextAreaElement }): void {
	if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey) || event.shiftKey || event.altKey) return;
	event.preventDefault();
	const form = event.currentTarget.form;
	// The button can sit outside the form, in the dialog's footer: form.elements has it all the same.
	const button = [...(form?.elements ?? [])].find((el) => el instanceof HTMLButtonElement && el.type === 'submit');
	// Holding the keys down repeats them, but asks once.
	if (button instanceof HTMLButtonElement && !button.disabled && !event.repeat) form?.requestSubmit(button);
}
