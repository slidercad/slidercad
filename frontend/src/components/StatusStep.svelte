<script lang="ts">
	import LucideCheck from '~icons/lucide/check';
	import LucideX from '~icons/lucide/x';

	/**
	 * The round marker beside one step of a checklist (Python, build123d,
	 * ocp_tessellate). Size and colours are --status-step-* tokens.
	 */
	interface Props {
		state: 'ok' | 'working' | 'warning' | 'error' | 'pending';
	}

	let { state }: Props = $props();
</script>

<span class="status-step status-step--{state}" aria-hidden="true">
	{#if state === 'ok'}
		<LucideCheck class="status-step__icon" />
	{:else if state === 'working'}
		<span class="loading size-(--status-step-icon-size) loading-spinner"></span>
	{:else if state === 'warning'}
		<span class="status-step__mark">!</span>
	{:else if state === 'error'}
		<LucideX class="status-step__icon" />
	{:else}
		<span class="status-step__dot"></span>
	{/if}
</span>
