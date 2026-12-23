<script lang="ts">
	import { iconButtonClass } from '../lib/iconButton';
	import { BUILT_IN_LAYOUTS, type NamedLayout } from '../lib/layout';
	import { layouts } from '../lib/layouts.svelte';
	import { allPanesKeys } from '../lib/paneHints';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideEye from '~icons/lucide/eye';
	import LucideEyeOff from '~icons/lucide/eye-off';
	import LucideListChecks from '~icons/lucide/list-checks';
	import LucidePlus from '~icons/lucide/plus';
	import LayoutIcon from './LayoutIcon.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * The title bar's menu of pane layouts: SliderCAD's own, then the user's, then what collapses all
	 * panes, and what saves and manages layouts.
	 */

	let allKeys = $derived(allPanesKeys(studio));

	/** The menu is open while something in it has the focus. */
	function closeMenu() {
		if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
	}

	function pick(layout: NamedLayout) {
		layouts.pick(layout);
		closeMenu();
	}

	function toggleAll() {
		workspaceLayout.toggleAll();
		closeMenu();
	}

	function openDialog(dialog: 'save' | 'manage') {
		closeMenu();
		layouts.dialog = dialog;
	}
</script>

{#snippet item(layout: NamedLayout, title: string)}
	<li>
		<MenuItem
			label={layout.name}
			{title}
			selected={layouts.inUse?.name === layout.name}
			onclick={() => pick(layout)}
		>
			{#snippet leading()}
				<LayoutIcon arrangement={layout.arrangement} class="menu-list__icon" />
			{/snippet}
		</MenuItem>
	</li>
{/snippet}

<div class="dropdown dropdown-end">
	<div
		tabindex="0"
		role="button"
		class={iconButtonClass({ size: 'titlebar' })}
		title="Layout view"
		aria-label="Layout view"
	>
		<LayoutIcon arrangement={workspaceLayout.arrangement} />
	</div>
	<ul class="menu-list dropdown-content w-52">
		{#each BUILT_IN_LAYOUTS as layout (layout.name)}
			{@render item(layout, 'Put every pane back where this layout has it, at its usual size')}
		{/each}
		{#if layouts.saved.length > 0}
			<li class="my-1 border-t border-base-300" role="separator"></li>
			<!-- They scroll once there are many, and the entries below stay in reach. -->
			<li class="max-h-64 overflow-y-auto">
				<ul class="flex flex-col gap-(--menu-list-gap)">
					{#each layouts.saved as layout (layout.name)}
						{@render item(layout, `${layout.name}: put every pane back as you saved it`)}
					{/each}
				</ul>
			</li>
		{/if}
		<li class="my-1 border-t border-base-300" role="separator"></li>
		<li>
			<MenuItem
				icon={workspaceLayout.anyOnScreen ? LucideEyeOff : LucideEye}
				label={workspaceLayout.anyOnScreen ? 'Collapse All Panes' : 'Restore Panes'}
				onclick={toggleAll}
			>
				{#snippet trailing()}
					{#if allKeys}
						<span class="hint">{allKeys}</span>
					{/if}
				{/snippet}
			</MenuItem>
		</li>
		<li>
			<MenuItem icon={LucidePlus} label="Save Current Layout…" onclick={() => openDialog('save')} />
		</li>
		{#if layouts.saved.length > 0}
			<li>
				<MenuItem icon={LucideListChecks} label="Manage Layouts…" onclick={() => openDialog('manage')} />
			</li>
		{/if}
	</ul>
</div>
