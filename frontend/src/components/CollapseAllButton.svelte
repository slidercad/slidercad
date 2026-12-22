<script lang="ts">
	import LucideChevronsDownUp from '~icons/lucide/chevrons-down-up';
	import LucideChevronsUpDown from '~icons/lucide/chevrons-up-down';
	import IconButton from './IconButton.svelte';

	/** Closes everything in a pane or, when nothing in it is open, opens it again. */
	interface Props {
		anyOpen: boolean;
		canExpand: boolean;
		onCollapse: () => void;
		onExpand: () => void;
	}

	let { anyOpen, canExpand, onCollapse, onExpand }: Props = $props();

	let expands = $derived(!anyOpen && canExpand);
</script>

<IconButton
	icon={expands ? LucideChevronsUpDown : LucideChevronsDownUp}
	label={expands ? 'Expand All' : 'Collapse All'}
	disabled={!anyOpen && !canExpand}
	onclick={() => (expands ? onExpand() : onCollapse())}
/>
