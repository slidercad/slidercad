<script lang="ts">
	import { PANES, type Destination, type PaneId } from '../lib/layout';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideAppWindow from '~icons/lucide/app-window';
	import LucideEllipsisVertical from '~icons/lucide/ellipsis-vertical';
	import LucidePanelBottom from '~icons/lucide/panel-bottom';
	import LucidePanelLeft from '~icons/lucide/panel-left';
	import LucidePanelRight from '~icons/lucide/panel-right';
	import LucidePanelTop from '~icons/lucide/panel-top';
	import ContextMenu from './ContextMenu.svelte';
	import { iconButtonClass } from '../lib/iconButton';
	import MenuItem from './MenuItem.svelte';

	/** The button in a pane's header that moves it elsewhere in the workspace. */
	let { pane }: { pane: PaneId } = $props();

	let button: HTMLButtonElement | undefined = $state();
	let position = $state<{ x: number; y: number } | null>(null);
	let label = $derived(`Move ${PANES[pane].title}`);

	function iconFor(to: Destination) {
		if (to.place === 'column') return to.side === 'left' ? LucidePanelLeft : LucidePanelRight;
		return { above: LucidePanelTop, below: LucidePanelBottom, tab: LucideAppWindow }[to.place];
	}

	function toggle() {
		const rect = button?.getBoundingClientRect();
		position = position || !rect ? null : { x: rect.left, y: rect.bottom };
	}

	function close() {
		position = null;
		button?.focus();
	}

	function move(to: Destination) {
		workspaceLayout.move(pane, to);
		close();
	}
</script>

<button
	type="button"
	bind:this={button}
	class={iconButtonClass({ quiet: true })}
	title={label}
	aria-label={label}
	aria-haspopup="menu"
	aria-expanded={position !== null}
	onclick={toggle}
>
	<LucideEllipsisVertical aria-hidden="true" />
</button>

<ContextMenu
	open={position !== null}
	x={position?.x ?? 0}
	y={position?.y ?? 0}
	{label}
	trigger={button}
	onClose={close}
>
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
