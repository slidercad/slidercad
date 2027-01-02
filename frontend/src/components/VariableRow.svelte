<script lang="ts">
	import LucidePenLine from '~icons/lucide/pen-line';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import { studio } from '../lib/studioState.svelte';
	import type { VariableLibrary, VariableEntry, VariableUsage } from '../lib/types';
	import { formatVariableValue, READ_ONLY_VARIABLES, type VariableAction } from '../lib/variables';
	import Badge from './Badge.svelte';
	import IconButton from './IconButton.svelte';
	import RowActionButton from './RowActionButton.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	let {
		entry,
		library,
		focused,
		start,
		onNavigate,
	}: {
		entry: VariableEntry;
		library?: VariableLibrary;
		focused: boolean;
		start: (action: VariableAction, entry: VariableEntry) => void;
		onNavigate?: () => void;
	} = $props();
	let expanded = $state(false);
	let row = $state<HTMLElement>();
	const shared = $derived(entry.scope === 'library');
	const locked = $derived(shared && library?.read_only);
	const reason = $derived(library?.read_only ? READ_ONLY_VARIABLES : undefined);
	const personal = $derived(studio.variables.catalog.find({ ...entry, scope: 'user_library' }));
	const view = $derived(studio.variables.catalog.forLibrary(entry.library_id));
	const replacement = $derived(shared && view.overridden(entry.name) ? view.get(entry.name) : undefined);
	const usages = $derived(studio.liveVariableUsages(entry));

	$effect(() => {
		if (focused) {
			expanded = true;
			row?.scrollIntoView?.({ block: 'nearest' });
		}
	});

	async function navigate(usage: VariableUsage) {
		if (usage.scope !== 'live') await studio.openVariableUsage(usage);
		onNavigate?.();
	}
</script>

<div bind:this={row} class="space-y-1 rounded-box border border-base-300 p-2" class:bg-base-200={focused}>
	<div class="flex flex-wrap items-center gap-1.5">
		<code class="min-w-0 text-xs font-semibold break-all">{entry.name}</code>
		<Badge>{replacement ? 'Library’s ' : ''}{formatVariableValue(entry)}</Badge>
		{#if replacement}<Badge tone="warning">Yours {formatVariableValue(replacement)}</Badge>{/if}
	</div>
	{#if entry.description}<p class="hint break-words">{entry.description}</p>{/if}
	<div class="flex flex-wrap items-center gap-1">
		<button
			type="button"
			class="hint mr-auto inline-flex cursor-pointer items-center gap-1"
			aria-label="Used by {entry.name}"
			aria-expanded={expanded}
			onclick={() => (expanded = !expanded)}
		>
			<LucideChevronDown class="size-3 {expanded ? '' : '-rotate-90'}" aria-hidden="true" />
			Used by · {usages.length}
			{usages.length === 1 ? 'use' : 'uses'}
		</button>
		{#if shared}
			{#if personal}
				<ToolbarButton
					label="Revert"
					ariaLabel="Revert {entry.name}"
					title="Remove your value for this library"
					onclick={() => start('revert', personal)}
				/>
			{:else}
				<ToolbarButton
					label="Override"
					ariaLabel="Override {entry.name}"
					onclick={() => start('override', entry)}
				/>
			{/if}
		{:else if library}
			<ToolbarButton
				label="Move to Library"
				ariaLabel="Move {entry.name} to Library"
				disabled={library.read_only}
				title={reason
					?? (entry.scope === 'global'
						? 'Copy into this library and keep the global variable'
						: 'Move into this library')}
				onclick={() => start('promote', entry)}
			/>
		{/if}
		<IconButton
			icon={LucidePenLine}
			label="Edit {entry.name}"
			title={shared ? reason : undefined}
			disabled={locked}
			quiet
			onclick={() => start('update', entry)}
		/>
		<ToolbarButton
			label="Rename"
			ariaLabel="Rename {entry.name}"
			title={shared ? reason : undefined}
			disabled={locked}
			quiet
			onclick={() => start('rename', entry)}
		/>
		<RowActionButton
			kind="delete"
			label="Delete {entry.name}"
			title={shared ? reason : undefined}
			disabled={locked}
			onclick={() => start('delete', entry)}
		/>
	</div>
	{#if expanded}
		<ul class="space-y-1 border-l border-base-300 pl-2">
			{#each usages as usage}
				<li>
					<button
						type="button"
						class="quiet-action text-left text-2xs"
						title="Open {usage.model_id} ({usage.preset_label})"
						onclick={() => navigate(usage)}
					>
						{usage.model_name} · {usage.preset_label} · <code>{usage.field_path}</code>
						{#if usage.unsaved}<Badge tone="warning" size="compact">Unsaved</Badge>{/if}
					</button>
				</li>
			{:else}
				<li class="hint">No linked fields.</li>
			{/each}
		</ul>
	{/if}
</div>
