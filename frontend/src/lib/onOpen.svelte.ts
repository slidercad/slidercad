import { untrack } from 'svelte';

/**
 * Calls `opened` each time a dialog opens, where it fills in or clears its form. Only opening does:
 * a change to what `opened` reads leaves an open dialog as the user has it.
 */
export function onOpen(isOpen: () => boolean, opened: () => void): void {
	const open = $derived(isOpen());
	$effect(() => {
		if (open) untrack(opened);
	});
}
