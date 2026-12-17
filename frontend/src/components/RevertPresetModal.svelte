<script lang="ts">
	import { pathBasename } from '../lib/paths';
	import { BASE_PRESET_KEY } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';

	/** Confirms dropping a user preset's changes to a project or base preset. */
	let reverting = $state(false);
	let formError = $state('');

	let preset = $derived(studio.presetForAction('revert'));
	let open = $derived(preset !== null);
	let scriptFile = $derived(pathBasename(studio.activeModel?.rel_path ?? ''));

	$effect(() => {
		if (open) formError = '';
	});

	function closeModal() {
		if (reverting) return;
		studio.presetActionTarget = null;
	}

	async function handleRevert() {
		if (!preset) return;
		reverting = true;
		formError = '';
		try {
			await studio.revertPreset(preset.key);
			studio.presetActionTarget = null;
		} catch (err) {
			formError = err instanceof Error ? err.message : String(err);
		} finally {
			reverting = false;
		}
	}
</script>

<DialogShell
	{open}
	title="Revert to Project Preset"
	subtitle={studio.activeModel?.name ?? ''}
	busy={reverting}
	width="w-[28rem]"
	draggable
	onclose={closeModal}
>
	{#if preset}
		<div class="space-y-3 text-xs">
			<p>
				Remove your user preset's changes to <span class="font-semibold">{preset.label}</span>?
				{#if preset.key === BASE_PRESET_KEY}
					It goes back to the defaults in <code>{scriptFile}</code>.
				{:else}
					It goes back to the project preset's values.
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
			<button type="button" class="btn btn-ghost btn-sm" disabled={reverting} onclick={closeModal}>Cancel</button>
			<button type="button" class="btn btn-error btn-sm" disabled={reverting} onclick={() => void handleRevert()}>
				{reverting ? 'Reverting…' : 'Revert'}
			</button>
		</div>
	{/snippet}
</DialogShell>
