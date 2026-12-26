<script lang="ts">
	import { errorMessage } from '../lib/errors';
	import { onOpen } from '../lib/onOpen.svelte';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';

	interface Props {
		/** A library and the folder in it to make one in, its root when empty. Open while given. */
		target: { libraryId: string; parent: string } | null;
		onClose: () => void;
	}

	let { target, onClose }: Props = $props();

	const formId = $props.id();

	let nameInputEl: HTMLInputElement | undefined = $state();
	let name = $state('');
	let creating = $state(false);
	let formError = $state('');

	let libraryName = $derived(
		studio.config.libraries.find((library) => library.id === target?.libraryId)?.name || target?.libraryId,
	);
	let preview = $derived([target?.parent, name.trim() || '<name>'].filter(Boolean).join('/'));

	onOpen(
		() => target !== null,
		() => {
			name = '';
			formError = '';
			queueMicrotask(() => nameInputEl?.focus());
		},
	);

	function closeModal() {
		if (creating) return;
		onClose();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!target) return;
		if (!name.trim()) {
			formError = 'Name is required.';
			nameInputEl?.focus();
			return;
		}

		creating = true;
		formError = '';
		try {
			await studio.createFolder(target.libraryId, target.parent, name.trim());
			onClose();
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			creating = false;
		}
	}
</script>

<DialogShell open={target !== null} title="New Folder" busy={creating} width="w-[28rem]" draggable onclose={closeModal}>
	<form id={formId} class="space-y-3" onsubmit={handleSubmit} novalidate>
		<FormField label="Name" for="new-folder-name-input">
			<!-- svelte-ignore a11y_autofocus -->
			<input
				bind:this={nameInputEl}
				id="new-folder-name-input"
				type="text"
				required
				autofocus
				bind:value={name}
				disabled={creating}
				oninput={() => (formError = '')}
				aria-invalid={formError ? 'true' : undefined}
				aria-describedby={formError ? 'new-folder-form-error' : 'new-folder-name-hint'}
				class="input-bordered input w-full font-mono text-xs input-sm"
				class:input-error={Boolean(formError)}
			/>
			<span id="new-folder-name-hint" class="hint mt-1 break-all">
				Creates <code>{preview}/</code> in <strong>{libraryName}</strong>.
			</span>
		</FormField>

		{#if formError}
			<Alert id="new-folder-form-error" variant="error">{formError}</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={creating} onclick={closeModal}>
				Cancel
			</button>
			<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={creating}>
				{creating ? 'Creating…' : 'Create Folder'}
			</button>
		</div>
	{/snippet}
</DialogShell>
