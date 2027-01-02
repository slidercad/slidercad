<script lang="ts">
	import { presetChanges } from '../lib/presetSelection';
	import { studio } from '../lib/studioState.svelte';
	import type { Preset } from '../lib/types';
	let { preset }: { preset: Preset } = $props();
</script>

{#each presetChanges(preset).variables as link (link)}
	<p class="hint">
		Changed by your variable <button
			type="button"
			class="quiet-action link"
			title="Manage variable {link}"
			onclick={() => studio.openVariables(link)}
		>
			{link}
		</button>.
	</p>
{/each}
