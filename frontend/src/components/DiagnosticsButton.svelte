<script lang="ts">
	import { studio } from '../lib/studioState.svelte';

	/** Offers the diagnostics report, wherever the app itself has failed. */
	interface Props {
		/** daisyUI button classes for where it sits. */
		class?: string;
	}

	let { class: className = 'btn-sm' }: Props = $props();
</script>

<button type="button" class="btn {className}" onclick={() => (studio.diagnosticsOpen = true)}>
	Save Diagnostics…
</button>
