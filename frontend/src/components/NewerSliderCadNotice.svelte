<script lang="ts">
	import * as api from '../lib/api';
	import { releasePageUrl } from '../lib/appUpdate';
	import { studio } from '../lib/studioState.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * Under a model failure in the viewport, when the model imports a `slidercad`
	 * name this SliderCAD's SDK does not have: the library was written for a newer
	 * SliderCAD, so say that and link the release instead of leaving only a traceback.
	 */
	interface Props {
		/** The missing name, from missingSdkName(). */
		name: string;
	}

	let { name }: Props = $props();

	let error = $state('');
	let url = $derived(releasePageUrl(studio.appUpdate));
	let latest = $derived(studio.appUpdate?.update_available ? studio.appUpdate.latest_version : '');
	let label = $derived(latest ? `Get SliderCAD v${latest}` : 'Get the latest SliderCAD');

	/** Desktop only: a browser follows the link itself. */
	async function openRelease(): Promise<void> {
		error = '';
		try {
			await api.openExternalUrl(url);
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	}
</script>

<div class="pointer-events-auto space-y-2 text-xs">
	<p class="opacity-75">
		This library uses <code class="font-mono">{name}</code>, which this version of SliderCAD does not have yet.
		Update SliderCAD to open it.
	</p>
	{#if studio.hasDesktop}
		<ToolbarButton {label} tone="primary" external onclick={() => void openRelease()} />
	{:else}
		<ToolbarButton {label} tone="primary" href={url} />
	{/if}
	{#if error}
		<p class="hint hint--error">{error}</p>
	{/if}
</div>
