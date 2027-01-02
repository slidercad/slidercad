<script lang="ts">
	import { untrack, onMount } from 'svelte';
	import { errorMessage } from '../lib/errors';
	import { studio } from '../lib/studioState.svelte';
	import type {
		CreateAndLinkVariable,
		ParamField,
		VariableEdit,
		VariableEntry,
		VariableLibrary,
		VariableImpact,
	} from '../lib/types';
	import { formatVariableValue, variableEdit, READ_ONLY_VARIABLES, type VariableAction } from '../lib/variables';
	import Alert from './Alert.svelte';
	import FormField from './FormField.svelte';
	import VariableImpactModal from './VariableImpactModal.svelte';

	let {
		action,
		entry,
		library: target,
		fromField,
		busy = $bindable(false),
		onclose,
	}: {
		fromField?: { field: ParamField; value: number; create: CreateAndLinkVariable };
		action: VariableAction;
		entry?: VariableEntry;
		library?: VariableLibrary;
		busy?: boolean;
		onclose: () => void;
	} = $props();
	const id = $props.id();
	const library = $derived(target ?? studio.variables.libraries.find((l) => l.id === studio.modelVariables.id));
	const initial = untrack(() => ({ entry, fromField }));
	let scope = $state(initial.entry?.scope ?? 'global');
	let name = $state(initial.entry?.name ?? '');
	let value = $state(String(initial.entry?.value ?? initial.fromField?.value ?? ''));
	let unit = $state(initial.entry?.unit ?? initial.fromField?.field.unit ?? '');
	let description = $state(initial.entry?.description ?? '');
	let error = $state('');
	let preview = $state<{ edit: VariableEdit; impact: VariableImpact; stale: boolean } | null>(null);
	const label = $derived(
		{
			create: 'New Variable',
			update: 'Edit',
			override: 'Override',
			revert: 'Revert',
			rename: 'Rename',
			delete: 'Delete',
			promote: 'Move to Library',
		}[action],
	);
	const title = $derived(entry ? label + ' ' + entry.name : label);
	let form = $state<HTMLFormElement>();
	onMount(() => {
		form?.querySelector('input')?.focus();
	});

	function escape(e: KeyboardEvent) {
		if (e.key === 'Escape' && !busy && !preview) {
			e.preventDefault();
			e.stopPropagation();
			onclose();
		}
	}

	async function submit() {
		if (busy || preview?.impact.problems.length) return;
		error = '';
		busy = true;
		try {
			const edit =
				preview?.edit
				?? variableEdit({
					action,
					entry,
					libraryId: library?.id ?? '',
					scope,
					name,
					value,
					unit,
					description,
					isInt: fromField?.field.type === 'int',
				});
			const impact = await (fromField
				? fromField.create(fromField.field.path, edit, preview?.impact.plan)
				: studio.variables.change(edit, preview?.impact.plan));
			if (impact) preview = { edit, impact, stale: !!preview };
			else onclose();
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<form
	bind:this={form}
	aria-label={title}
	class="space-y-2 text-xs"
	onsubmit={(e) => {
		e.preventDefault();
		void submit();
	}}
>
	<h3 class="font-semibold break-all">{title}</h3>
	{#if action === 'create'}
		<FormField label="Keep in" for={id + '-scope'} help={library?.read_only ? READ_ONLY_VARIABLES : undefined}>
			<select
				disabled={busy}
				class="select w-full select-sm"
				id={id + '-scope'}
				value={scope}
				onchange={(e) => (scope = e.currentTarget.value)}
			>
				<option value="global">All libraries (yours)</option>
				{#if library}
					<option value="user_library">Only {library.name} (yours)</option>
					{#if !library.read_only}<option value="library">In {library.name} (shared)</option>{/if}
				{/if}
			</select>
		</FormField>
	{/if}
	{#if action === 'create' || action === 'rename'}
		<FormField label={entry ? 'New name' : 'Name'} for={id + '-name'}>
			<input
				disabled={busy}
				onkeydown={escape}
				class="input w-full font-mono input-sm"
				id={id + '-name'}
				aria-label={entry ? 'New name for ' + entry.name : 'Variable name'}
				bind:value={name}
				spellcheck={false}
				autocomplete="off"
			/>
		</FormField>
	{/if}
	{#if action === 'update' || action === 'create' || action === 'override'}
		{#if action === 'override'}<p class="hint">
				Use your own value in {library?.name}. The library keeps its value.
			</p>{/if}
		<div class="flex gap-2">
			<FormField label="Value" for={id + '-value'}>
				<input
					disabled={busy}
					onkeydown={escape}
					class="input w-full input-sm"
					id={id + '-value'}
					aria-label={entry ? 'Edit value for ' + entry.name : 'Variable value'}
					bind:value
				/>
			</FormField>
			<FormField label="Unit" for={id + '-unit'}>
				<input
					disabled={busy}
					onkeydown={escape}
					class="input w-full input-sm"
					id={id + '-unit'}
					aria-label={entry ? 'Edit unit for ' + entry.name : 'Variable unit'}
					bind:value={unit}
				/>
			</FormField>
		</div>
		<FormField label="Description" for={id + '-description'}>
			<input
				disabled={busy}
				onkeydown={escape}
				class="input w-full input-sm"
				id={id + '-description'}
				aria-label={entry ? 'Edit description for ' + entry.name : 'Variable description'}
				bind:value={description}
			/>
		</FormField>
	{:else if action === 'promote' && entry}
		<p>
			{entry.scope === 'global' ? 'Copy' : 'Move'} <code>{entry.name}</code> ({formatVariableValue(entry)}) into {library?.name}?
			{#if entry.scope === 'global'}Your global variable will be kept.{/if}
			{#if library && studio.variables.catalog.own(library.id, entry.name)}This replaces the library’s value.{/if}
		</p>
	{:else if action === 'revert'}
		<p>
			Remove your value for {library?.name}? Your global value will apply if you have one. Otherwise the library’s
			value applies.
		</p>
	{:else if action === 'delete' && entry}
		<p>
			Delete <code>{entry.name}</code>? Links in your presets keep using the name if another value is available.
			Other affected links become the number {formatVariableValue(entry)}.
		</p>
	{/if}
	{#if error && !preview}<Alert variant="error">{error}</Alert>{/if}
	<div class="flex justify-end gap-2">
		<button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={onclose}>Cancel</button>
		<button type="submit" class="btn btn-sm {action === 'delete' ? 'btn-error' : 'btn-primary'}" disabled={busy}>
			{fromField ? 'Create & Link' : action === 'create' ? 'Create' : action === 'update' ? 'Save' : label}
		</button>
	</div>
</form>
{#if preview}
	{@const edit = preview.edit}
	{@const detail =
		'value' in edit
			? edit.name + ' = ' + formatVariableValue(edit)
			: edit.action === 'rename'
				? edit.name + ' → ' + edit.new_name
				: edit.name}
	<VariableImpactModal
		title={library?.name + ' · ' + label + ' · ' + detail}
		{busy}
		{error}
		impact={preview.impact}
		stale={preview.stale}
		onclose={() => {
			preview = null;
			error = '';
		}}
		apply={submit}
	/>
{/if}
