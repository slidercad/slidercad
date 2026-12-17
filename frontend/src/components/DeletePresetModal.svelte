<script lang="ts">
	import { pathBasename } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';

	/** Confirms deleting one preset, from the Explorer's preset menu. */
	let deleting = $state(false);
	let formError = $state('');

	let preset = $derived(studio.presetForAction('delete'));
	let open = $derived(preset !== null);
	let presetsFile = $derived(pathBasename(studio.activeModel?.presets_path ?? '') || 'presets.json');

	$effect(() => {
		if (open) formError = '';
	});

	function closeModal() {
		if (deleting) return;
		studio.presetActionTarget = null;
	}

	async function handleDelete() {
		if (!preset) return;
		deleting = true;
		formError = '';
		try {
			await studio.deletePreset(preset.key, preset.source);
			studio.presetActionTarget = null;
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			deleting = false;
		}
	}
</script>

<DialogShell
	{open}
	title="Delete Preset"
	subtitle={studio.activeModel?.name ?? ''}
	busy={deleting}
	width="w-[28rem]"
	draggable
	onclose={closeModal}
>
	{#if preset}
		<div class="space-y-3 text-xs">
			<p>
				Delete <span class="font-semibold">{preset.label}</span>? It is removed from
				{#if preset.source === 'user'}
					the presets saved on this computer.
				{:else}
					the library's <code>{presetsFile}</code>{#if preset.user_layer}, along with your user preset's
						changes to it{/if}.
				{/if}
				This cannot be undone.
			</p>
			{#if formError}
				<Alert variant="error" compact>{formError}</Alert>
			{/if}
		</div>
	{/if}

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={deleting} onclick={closeModal}>Cancel</button>
			<button type="button" class="btn btn-error btn-sm" disabled={deleting} onclick={() => void handleDelete()}>
				{deleting ? 'Deleting…' : 'Delete'}
			</button>
		</div>
	{/snippet}
</DialogShell>
