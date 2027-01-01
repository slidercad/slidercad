import { tick } from 'svelte';

/**
 * The search of a pane, behind the magnifier in its header. Its field stays for as long as there is text in it, so
 * that a pane never leaves something out without saying why.
 */
export class PaneSearch {
	query = $state('');
	private opened = $state(false);
	isOpen = $derived(this.opened || this.query.trim() !== '');
	/** The field, while it is on screen. */
	input: HTMLInputElement | undefined;

	/** Shows the field, ready to type in. */
	async open(): Promise<void> {
		this.opened = true;
		await tick();
		this.input?.focus();
		this.input?.select();
	}

	close(): void {
		this.query = '';
		this.opened = false;
	}

	toggle(): void {
		if (this.isOpen) this.close();
		else void this.open();
	}

	/** Escape clears the text, and then closes the field. */
	handleKey(event: KeyboardEvent): void {
		if (event.key !== 'Escape') return;
		event.preventDefault();
		if (this.query) {
			this.query = '';
			this.opened = true;
		} else {
			this.close();
		}
	}
}
