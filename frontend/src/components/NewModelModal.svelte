<script lang="ts">
	import { untrack } from 'svelte';
	import { studio } from '../lib/studioState.svelte';
	import type { ModelRole } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';
	import FormField from './FormField.svelte';

	interface Props {
		open: boolean;
		initialLibraryId?: string;
		/** A folder of that library to create the model in, as `parts/clips`; its root when empty. */
		initialFolder?: string;
		onClose: () => void;
	}

	let { open, initialLibraryId, initialFolder = '', onClose }: Props = $props();

	const formId = $props.id();
	const ROLE_NAMES: Record<ModelRole, string> = { model: 'Model', component: 'Component', spec: 'Spec' };

	let nameInputEl: HTMLInputElement | undefined = $state();

	let modelName = $state('');
	let libraryId = $state('');
	let template = $state<'parametric' | 'script'>('parametric');
	let role = $state<ModelRole>('model');
	let creating = $state(false);
	let formError = $state('');

	let targetLibraryName = $derived.by(() => {
		const lib = studio.writableLibraries.find((l) => l.id === libraryId);
		return lib?.name || lib?.id || 'the library';
	});

	// Picking another library leaves the folder behind.
	let folder = $derived(libraryId === initialLibraryId ? initialFolder : '');

	let previewName = $derived.by(() => {
		const trimmed = modelName.trim();
		if (!trimmed) return '<name>';
		return trimmed.toLowerCase().endsWith('.py') ? trimmed.slice(0, -3).trim() || '<name>' : trimmed;
	});

	function initializeForm() {
		modelName = '';
		template = 'parametric';
		role = 'model';
		formError = '';
		const libs = studio.writableLibraries;
		const activeLib = studio.activeModel?.library_id;
		if (initialLibraryId && libs.some((l) => l.id === initialLibraryId)) {
			libraryId = initialLibraryId;
		} else if (activeLib && libs.some((l) => l.id === activeLib)) {
			libraryId = activeLib;
		} else {
			libraryId = libs[0]?.id ?? '';
		}
	}

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			wasOpen = true;
			untrack(() => initializeForm());
			queueMicrotask(() => {
				nameInputEl?.focus();
			});
		} else if (!open && wasOpen) {
			wasOpen = false;
		}
	});

	function closeModal() {
		if (creating) return;
		onClose();
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (studio.writableLibraries.length === 0) return;
		const trimmed = modelName.trim();
		if (!trimmed) {
			formError = 'Name is required.';
			nameInputEl?.focus();
			return;
		}

		creating = true;
		formError = '';
		try {
			await studio.scaffoldNewModel({
				name: trimmed,
				template,
				role,
				...(libraryId ? { library_id: libraryId } : {}),
				...(folder ? { folder } : {}),
			});
			creating = false;
			closeModal();
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			creating = false;
		}
	}
</script>

<DialogShell
	{open}
	title="Create New"
	busy={creating}
	width="w-[34rem]"
	draggable
	resizable
	storageKey="new-model"
	onclose={closeModal}
>
	<form id={formId} class="space-y-3" onsubmit={handleSubmit} novalidate>
		<FormField label="Name" for="new-model-name-input">
			<!-- svelte-ignore a11y_autofocus -->
			<input
				bind:this={nameInputEl}
				id="new-model-name-input"
				type="text"
				required
				autofocus
				bind:value={modelName}
				disabled={creating}
				oninput={() => {
					if (formError) formError = '';
				}}
				aria-invalid={formError ? 'true' : undefined}
				aria-describedby={formError ? 'new-model-form-error' : 'new-model-name-hint'}
				placeholder="e.g. cable_clip or CableClip"
				class="input-bordered input w-full font-mono text-xs input-sm"
				class:input-error={Boolean(formError)}
			/>
			<span id="new-model-name-hint" class="hint mt-1 break-all">
				{#if folder}
					Creates <code>{folder}/{previewName}/{previewName}.py</code> in
					<strong>{targetLibraryName}</strong>.
				{:else}
					Creates <code>{previewName}/{previewName}.py</code> at the root of
					<strong>{targetLibraryName}</strong>. Move it anywhere afterwards.
				{/if}
			</span>
		</FormField>

		{#if studio.writableLibraries.length === 0}
			<Alert variant="warning" title="No library you can add models to">
				<p>
					Every library is read-only. Add a folder of your own in Manage Libraries, or turn off read-only for
					one of them.
				</p>
			</Alert>
		{:else if studio.writableLibraries.length > 1}
			<FormField label="Library" for="new-model-library-select">
				<select
					id="new-model-library-select"
					bind:value={libraryId}
					disabled={creating}
					class="select-bordered select w-full text-xs select-sm"
				>
					{#each studio.writableLibraries as lib (lib.id)}
						<option value={lib.id}>{lib.name || lib.id}</option>
					{/each}
				</select>
			</FormField>
		{/if}

		<fieldset class="space-y-1.5">
			<legend class="text-xs font-semibold">Role</legend>
			<div class="grid grid-cols-3 gap-2">
				<label
					class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
						role === 'model'
							? 'border-primary bg-primary/5'
							: 'border-base-300 bg-base-100 hover:border-base-content/25'
					}`}
				>
					<input
						type="radio"
						name="new-model-role"
						value="model"
						disabled={creating}
						bind:group={role}
						class="radio mt-0.5 radio-xs radio-primary"
					/>
					<span class="leading-tight">
						<span class="block font-medium">Model</span>
						<span class="hint">Built on its own.</span>
					</span>
				</label>

				<label
					class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
						role === 'component'
							? 'border-primary bg-primary/5'
							: 'border-base-300 bg-base-100 hover:border-base-content/25'
					}`}
				>
					<input
						type="radio"
						name="new-model-role"
						value="component"
						disabled={creating}
						bind:group={role}
						class="radio mt-0.5 radio-xs radio-primary"
					/>
					<span class="leading-tight">
						<span class="block font-medium">Component</span>
						<span class="hint">Embedded part.</span>
					</span>
				</label>

				<label
					class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
						role === 'spec'
							? 'border-primary bg-primary/5'
							: 'border-base-300 bg-base-100 hover:border-base-content/25'
					}`}
				>
					<input
						type="radio"
						name="new-model-role"
						value="spec"
						disabled={creating}
						bind:group={role}
						onchange={() => {
							template = 'parametric';
						}}
						class="radio mt-0.5 radio-xs radio-primary"
					/>
					<span class="leading-tight">
						<span class="block font-medium">Spec</span>
						<span class="hint">Shared values only.</span>
					</span>
				</label>
			</div>
		</fieldset>

		<fieldset class="space-y-1.5">
			<legend class="text-xs font-semibold">Template</legend>
			<div class="grid grid-cols-2 gap-2">
				<label
					class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs ${
						template === 'parametric'
							? 'border-primary bg-primary/5'
							: 'border-base-300 bg-base-100 hover:border-base-content/25'
					}`}
				>
					<input
						type="radio"
						name="new-model-template"
						value="parametric"
						disabled={creating}
						bind:group={template}
						class="radio mt-0.5 radio-xs radio-primary"
					/>
					<span class="leading-tight">
						<span class="block font-medium">Parametric</span>
						<span class="hint">Uses <code>@dataclass</code> UI parameters.</span>
					</span>
				</label>

				<label
					class={`flex items-start gap-2 rounded-box border p-2.5 text-xs ${
						role === 'spec'
							? 'cursor-not-allowed border-base-300 bg-base-100 opacity-45'
							: template === 'script'
								? 'cursor-pointer border-primary bg-primary/5'
								: 'cursor-pointer border-base-300 bg-base-100 hover:border-base-content/25'
					}`}
				>
					<input
						type="radio"
						name="new-model-template"
						value="script"
						disabled={creating || role === 'spec'}
						bind:group={template}
						class="radio mt-0.5 radio-xs radio-primary"
					/>
					<span class="leading-tight">
						<span class="block font-medium">Simple Script</span>
						<span class="hint">Direct <code>build123d</code> script.</span>
					</span>
				</label>
			</div>
		</fieldset>

		{#if formError}
			<Alert id="new-model-form-error" variant="error">
				{formError}
			</Alert>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={creating} onclick={closeModal}>
				Cancel
			</button>
			<button
				type="submit"
				form={formId}
				class="btn btn-primary btn-sm"
				disabled={creating || studio.writableLibraries.length === 0}
			>
				{#if creating}
					<span class="loading loading-xs loading-spinner"></span>
					Creating…
				{:else}
					Create {ROLE_NAMES[role]}
				{/if}
			</button>
		</div>
	{/snippet}
</DialogShell>
