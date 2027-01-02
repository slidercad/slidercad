<script lang="ts">
	import LucidePlus from '~icons/lucide/plus';
	import { studio } from '../lib/studioState.svelte';
	import type { VariableEntry, VariableLibrary } from '../lib/types';
	import { sameVariable, variableGroups, READ_ONLY_VARIABLES, type VariableAction } from '../lib/variables';
	import Alert from './Alert.svelte';
	import ToolbarButton from './ToolbarButton.svelte';
	import LibraryPicker from './LibraryPicker.svelte';
	import VariableRow from './VariableRow.svelte';
	import VariableEditor from './VariableEditor.svelte';

	let {
		mode = 'modal',
		onNavigate,
		onBusyChange,
	}: {
		mode?: 'modal' | 'pane';
		onNavigate?: () => void;
		onBusyChange?: (busy: boolean) => void;
	} = $props();

	const variables = studio.variables;
	let search = $state('');
	let selected = $state('');
	let busy = $state(false);
	let editing = $state<{ action: VariableAction; entry?: VariableEntry; library?: VariableLibrary } | null>(null);
	const focus = $derived(mode === 'modal' ? variables.focus : null);
	const active = $derived(studio.activeModel?.library_id);
	const libraries = $derived(
		[...variables.libraries].sort((a, b) => Number(b.id === active) - Number(a.id === active)),
	);
	const library = $derived(libraries.find((l) => l.id === (selected || focus?.libraryId)) ?? libraries[0]);
	const groups = $derived(variableGroups(variables.variables, library?.id ?? '', search));
	const focused = $derived(focus ? variables.catalog.resolve(focus.libraryId, focus.name) : undefined);
	function resetView() {
		selected = '';
		search = '';
		editing = null;
	}
	$effect(() => {
		onBusyChange?.(busy);
	});
	$effect(() => {
		void active;
		selected = '';
	});
	$effect(() => {
		if (mode !== 'modal') return;
		void variables.modalOpen;
		resetView();
	});
	$effect(() => {
		if (!focus) return;
		resetView();
	});

	function start(action: VariableAction, entry?: VariableEntry) {
		editing = { action, entry, library };
	}

	export function cancelActiveInline(): boolean {
		if (busy) return true;
		if (!editing) return false;
		editing = null;
		return true;
	}
</script>

<div class="space-y-2.5 {mode === 'pane' ? 'p-2.5' : ''}">
	{#if variables.loadError}
		<Alert variant="warning" title="Could not load variables">
			<p>{variables.loadError}</p>
			{#if variables.corruptBackupPath}<p class="path-text break-all">
					Backup saved at {variables.corruptBackupPath}
				</p>{/if}
		</Alert>
	{/if}
	{#if editing}
		<VariableEditor {...editing} bind:busy onclose={() => (editing = null)} />
	{:else}
		{#if library}
			<LibraryPicker
				{libraries}
				selected={library.id}
				value={library.name || library.id}
				onPick={(id) => {
					selected = id;
					search = '';
				}}
			/>
			{#if library.read_only}<p class="hint">{READ_ONLY_VARIABLES}</p>{/if}
			{#if library.load_error}<Alert variant="error">{library.load_error}</Alert>{/if}
		{/if}
		<div class="flex flex-wrap items-center justify-between gap-2">
			{#if variables.variables.length}
				<input
					type="search"
					class="input min-w-0 flex-1 input-xs"
					placeholder="Filter variables…"
					aria-label="Filter variables"
					bind:value={search}
				/>
			{/if}
			<ToolbarButton icon={LucidePlus} label="New Variable" tone="primary" onclick={() => start('create')} />
		</div>
		{#each groups as group (group.scope)}
			<section class="space-y-1.5" aria-label={group.label}>
				<h3 class="text-xs font-semibold">{group.label}</h3>
				{#each group.entries as entry (entry.name)}
					<VariableRow {entry} {library} focused={sameVariable(focused, entry)} {onNavigate} {start} />
				{/each}
			</section>
		{:else}
			<p class="hint">
				{variables.loading
					? 'Loading variables…'
					: search
						? 'No variables match this filter.'
						: 'No variables yet. Create one, then type =name in a number field.'}
			</p>
		{/each}
	{/if}
</div>
