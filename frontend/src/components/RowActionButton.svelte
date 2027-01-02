<script lang="ts">
	import LucideUndo2 from '~icons/lucide/undo-2';
	import TrashIcon from './TrashIcon.svelte';
	import XIcon from './XIcon.svelte';

	interface Props {
		/**
		 * 'remove' (✕) takes something off a list and loses nothing, such as a library
		 * folder that stays on disk; 'delete' (trash) loses its content, such as a preset;
		 * 'discard' (↶) loses the changes to something that stays.
		 */
		kind: 'remove' | 'delete' | 'discard';
		/** Accessible name and tooltip, naming the thing: "Remove library", "Delete Spool holder". */
		label: string;
		/** A tooltip that differs from the label, for example why the button is disabled. */
		title?: string;
		disabled?: boolean;
		/**
		 * A CSS length, ideally a token, for a row whose neighbours are not daisyUI's
		 * small buttons. By default the button is the size of `btn-xs`.
		 */
		size?: string;
		onclick: (event: MouseEvent) => void;
	}

	let { kind, label, title, disabled = false, size, onclick }: Props = $props();
</script>

<button
	type="button"
	class="row-action"
	style:--row-action-size={size}
	aria-label={label}
	title={title ?? label}
	{disabled}
	{onclick}
>
	{#if kind === 'delete'}
		<TrashIcon class="row-action__icon" />
	{:else if kind === 'discard'}
		<LucideUndo2 class="row-action__icon" aria-hidden="true" />
	{:else}
		<XIcon class="row-action__icon" />
	{/if}
</button>
