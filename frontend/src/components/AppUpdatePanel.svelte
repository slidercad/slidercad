<script lang="ts">
	import * as api from '../lib/api';
	import { describeAppUpdate } from '../lib/appUpdate';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import FormField from './FormField.svelte';
	import LucideExternalLink from '~icons/lucide/external-link';

	interface Props {
		/** Draft of check_for_updates; the parent commits it through onToggle. */
		checkForUpdates: boolean;
		disabled?: boolean;
		onToggle: () => void;
	}

	let { checkForUpdates = $bindable(), disabled = false, onToggle }: Props = $props();

	let checking = $state(false);
	let error = $state('');

	let summary = $derived(describeAppUpdate(studio.appUpdate));
	let releaseUrl = $derived(summary.available ? (studio.appUpdate?.release_url ?? '') : '');
	let checkedTitle = $derived(
		studio.appUpdate?.checked_at
			? `Last checked ${new Date(studio.appUpdate.checked_at).toLocaleString()}`
			: undefined,
	);

	/** Clears a stale error when Settings reopens. */
	export function reset(): void {
		error = '';
	}

	function message(err: unknown): string {
		return err instanceof Error ? err.message : String(err);
	}

	async function check(): Promise<void> {
		checking = true;
		error = '';
		try {
			await studio.checkForAppUpdate();
		} catch (err) {
			error = message(err);
		} finally {
			checking = false;
		}
	}

	async function openRelease(): Promise<void> {
		error = '';
		try {
			await api.openExternalUrl(releaseUrl);
		} catch (err) {
			error = message(err);
		}
	}
</script>

<FormField
	label="Updates"
	help="When on, SliderCAD asks GitHub at most every six hours. Nothing is downloaded or installed without you."
>
	<label class="flex cursor-pointer items-center gap-2">
		<input
			type="checkbox"
			class="checkbox checkbox-xs"
			bind:checked={checkForUpdates}
			onchange={onToggle}
			{disabled}
		/>
		<span>Automatically check for SliderCAD and library updates</span>
	</label>
	<div class="flex flex-wrap items-center gap-2">
		<button type="button" class="btn btn-sm" disabled={disabled || checking} onclick={() => void check()}>
			{checking ? 'Checking…' : 'Check for Updates'}
		</button>
		<span class={summary.available ? 'text-2xs font-semibold' : 'hint'} title={checkedTitle} aria-live="polite">
			{summary.text}
		</span>
		{#if releaseUrl}
			{#if studio.hasDesktop}
				<button type="button" class="btn btn-primary btn-sm" onclick={() => void openRelease()}>
					Open Release Page
					<LucideExternalLink class="size-4" aria-hidden="true" />
				</button>
			{:else}
				<a class="btn btn-primary btn-sm" href={releaseUrl} target="_blank" rel="noopener noreferrer">
					Open Release Page
					<LucideExternalLink class="size-4" aria-hidden="true" />
				</a>
			{/if}
		{/if}
	</div>
	{#if error}
		<Alert variant="error" compact>{error}</Alert>
	{/if}
</FormField>
