<script lang="ts">
	import * as api from '../lib/api';
	import { releasePageUrl } from '../lib/appUpdate';
	import { errorMessage } from '../lib/errors';
	import { studio } from '../lib/studioState.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * Under a model failure in the viewport, when the model imports a `slidercad`
	 * name this SliderCAD's SDK does not have: either the library targets a newer
	 * SliderCAD or an older library references a removed/renamed name.
	 */
	interface Props {
		/** The missing name, from missingSdkName(). */
		name: string;
	}

	let { name }: Props = $props();

	let error = $state('');
	let url = $derived(releasePageUrl(studio.appUpdate));
	let latest = $derived(studio.appUpdate?.update_available ? studio.appUpdate.latest_version : '');
	let label = $derived(latest ? `Get SliderCAD v${latest}` : 'Check SliderCAD releases');

	/** Desktop only: a browser follows the link itself. */
	async function openRelease(): Promise<void> {
		error = '';
		try {
			await api.openExternalUrl(url);
		} catch (err) {
			error = errorMessage(err);
		}
	}
</script>

<div class="pointer-events-auto space-y-2 text-xs">
	<p class="opacity-75">
		This model imports <code class="font-mono">{name}</code>, which this version of SliderCAD's SDK does not have.
		It may require a newer SliderCAD, or an older library may need updating.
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
