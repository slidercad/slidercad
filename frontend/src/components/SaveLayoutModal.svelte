<script lang="ts">
	import { untrack } from 'svelte';
	import { errorMessage } from '../lib/errors';
	import { cleanLayoutName, layouts } from '../lib/layouts.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';

	/** Saves the panes as they are under a name, or updates the user's layout that already has it. */
	const formId = $props.id();

	let nameInputEl: HTMLInputElement | undefined = $state();
	let name = $state('');
	let saving = $state(false);
	let formError = $state('');

	let open = $derived(layouts.dialog === 'save');
	let cleanName = $derived(cleanLayoutName(name));
	let updated = $derived(layouts.findSaved(cleanName));
	let isBuiltIn = $derived(layouts.isBuiltIn(cleanName));

	$effect(() => {
		if (!open) return;
		// Saving again after a change updates the layout it was made to.
		name = untrack(() => layouts.lastSaved?.name ?? '');
		formError = '';
		queueMicrotask(() => {
			nameInputEl?.focus();
			nameInputEl?.select();
		});
	});

	function closeModal() {
		if (!saving) layouts.dialog = null;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (saving || !cleanName || isBuiltIn) return;
		saving = true;
		formError = '';
		try {
			await layouts.save(cleanName);
			layouts.dialog = null;
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			saving = false;
		}
	}
</script>

<DialogShell {open} title="Save Layout" busy={saving} width="w-[28rem]" draggable onclose={closeModal}>
	<form id={formId} class="space-y-4" aria-label="Save Layout" onsubmit={handleSubmit} novalidate>
		<FormField label="Name" for="layout-name-input" inline>
			<input
				bind:this={nameInputEl}
				id="layout-name-input"
				type="text"
				bind:value={name}
				disabled={saving}
				maxlength="60"
				placeholder="e.g. Wide README"
				aria-invalid={isBuiltIn ? 'true' : undefined}
				aria-describedby="layout-name-hint"
				class="input-bordered input w-full input-sm"
				class:input-error={isBuiltIn}
			/>
			<p id="layout-name-hint" class="hint" class:hint--error={isBuiltIn}>
				{#if isBuiltIn}
					That is one of SliderCAD's own layouts. Choose another name.
				{:else if updated}
					Updates your layout "{updated.name}" to the panes as they are now.
				{:else}
					Saves where each pane is, its size, and which are collapsed.
				{/if}
			</p>
		</FormField>
		{#if formError}
			<Alert variant="error" compact>{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={saving} onclick={closeModal}>Cancel</button>
			<button
				type="submit"
				form={formId}
				class="btn btn-primary btn-sm"
				disabled={saving || !cleanName || isBuiltIn}
			>
				{saving ? 'Saving…' : updated ? 'Update' : 'Save'}
			</button>
		</div>
	{/snippet}
</DialogShell>
