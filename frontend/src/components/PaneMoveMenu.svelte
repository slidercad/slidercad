<script lang="ts">
	import { PANES, type Destination, type PaneId } from '../lib/layout';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideAppWindow from '~icons/lucide/app-window';
	import LucidePanelBottom from '~icons/lucide/panel-bottom';
	import LucidePanelLeft from '~icons/lucide/panel-left';
	import LucidePanelRight from '~icons/lucide/panel-right';
	import LucidePanelTop from '~icons/lucide/panel-top';
	import ContextMenu from './ContextMenu.svelte';
	import MenuItem from './MenuItem.svelte';

	/** The right-click menu of a pane's header: everything dragging the header does, for the keyboard too. */
	interface Props {
		pane: PaneId;
		x: number;
		y: number;
		onClose: () => void;
	}

	let { pane, x, y, onClose }: Props = $props();

	function iconFor(to: Destination) {
		if (to.place === 'column') return to.side === 'left' ? LucidePanelLeft : LucidePanelRight;
		return { above: LucidePanelTop, below: LucidePanelBottom, tab: LucideAppWindow }[to.place];
	}

	function move(to: Destination) {
		workspaceLayout.move(pane, to);
		onClose();
	}
</script>

<ContextMenu open {x} {y} label="Move {PANES[pane].title}" {onClose}>
	{#each workspaceLayout.moveOptions(pane) as { to, label, fits } (label)}
		<MenuItem
			icon={iconFor(to)}
			{label}
			disabled={!fits}
			title={fits ? undefined : 'Widen the window to make room for this'}
			onclick={() => move(to)}
		/>
	{/each}
</ContextMenu>
