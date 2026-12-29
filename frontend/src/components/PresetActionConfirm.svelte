<script lang="ts">
	import type { Snippet } from 'svelte';
	import { errorMessage } from '../lib/errors';
	import { studio, type PresetAction } from '../lib/studioState.svelte';
	import type { Preset } from '../lib/types';
	import Alert from './Alert.svelte';
	import DialogShell from './DialogShell.svelte';

	/**
	 * Confirms one action on one preset, opened through `studio.presetActionTarget`: the question
	 * comes from `children`, and `run` does the work, its error staying in the dialog.
	 */
	interface Props {
		action: Exclude<PresetAction, 'verify'>;
		title: string;
		confirmLabel: string;
		busyLabel: string;
		/** For an action that loses something: the confirm button is red. */
		danger?: boolean;
		width?: string;
		run: (preset: Preset) => Promise<void>;
		children: Snippet<[Preset]>;
		extra?: Snippet<[Preset]>;
	}

	let {
		action,
		title,
		confirmLabel,
		busyLabel,
		danger = false,
		width = 'w-[28rem]',
		run,
		children,
		extra,
	}: Props = $props();

	let busy = $state(false);
	let formError = $state('');

	let preset = $derived(studio.presetForAction(action));
	let open = $derived(preset !== null);

	$effect(() => {
		const key = preset?.key;
		if (key !== undefined) formError = '';
	});

	$effect(() => {
		if (studio.presetActionTarget?.action === action && !preset && !busy) {
			studio.presetActionTarget = null;
		}
	});

	function closeModal() {
		if (busy) return;
		studio.presetActionTarget = null;
	}

	async function confirm() {
		if (!preset) return;
		busy = true;
		formError = '';
		try {
			await run(preset);
			studio.presetActionTarget = null;
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<DialogShell {open} {title} subtitle={studio.activeModel?.name ?? ''} {busy} {width} draggable onclose={closeModal}>
	{#if preset}
		<div class="space-y-3 text-xs">
			<p>{@render children(preset)}</p>
			{#if extra}
				{@render extra(preset)}
			{/if}
			{#if formError}
				<Alert variant="error" compact>{formError}</Alert>
			{/if}
		</div>
	{/if}

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" disabled={busy} onclick={closeModal}>Cancel</button>
			<button
				type="button"
				class="btn btn-sm {danger ? 'btn-error' : 'btn-primary'}"
				disabled={busy}
				onclick={() => void confirm()}
			>
				{busy ? busyLabel : confirmLabel}
			</button>
		</div>
	{/snippet}
</DialogShell>
