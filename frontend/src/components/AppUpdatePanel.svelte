<script lang="ts">
	import * as api from '../lib/api';
	import { describeAppUpdate } from '../lib/appUpdate';
	import { studio } from '../lib/studioState.svelte';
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
	let releaseUrl = $derived(studio.appUpdate?.update_available ? (studio.appUpdate.release_url ?? '') : '');
	const toneClass = { success: 'hint--success', warning: 'hint--warning', neutral: '' } as const;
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

<FormField label="Updates">
	<label class="flex cursor-pointer items-center gap-2">
		<input
			type="checkbox"
			class="checkbox checkbox-xs"
			bind:checked={checkForUpdates}
			onchange={onToggle}
			{disabled}
		/>
		<span>Check for updates on startup</span>
	</label>
	<div class="flex flex-wrap items-center gap-2">
		<button type="button" class="btn btn-sm" disabled={disabled || checking} onclick={() => void check()}>
			{checking ? 'Checking…' : 'Check for Updates'}
		</button>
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
	<!-- Always present, so a screen reader announces each new result. -->
	<p aria-live="polite">
		{#if error}
			<span class="hint hint--error">{error}</span>
		{:else if summary}
			<span class="hint {toneClass[summary.tone]}" title={checkedTitle}>{summary.text}</span>
		{/if}
	</p>
</FormField>
