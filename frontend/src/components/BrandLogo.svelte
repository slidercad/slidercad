<script lang="ts">
	/** The SliderCAD cube and name. */
	interface Props {
		/** Large for the welcome screen, compact for the title bar. */
		size?: 'large' | 'compact';
		/** Orange instead of the brand colour, to tell a dev window from an installed SliderCAD. */
		dev?: boolean;
		class?: string;
	}

	let { size = 'large', dev = import.meta.env.DEV, class: className = '' }: Props = $props();
</script>

{#snippet cubeSvg(svgClass: string)}
	<svg
		xmlns="http://www.w3.org/2000/svg"
		class={svgClass}
		viewBox="0.5 3.5 29 17"
		fill="none"
		stroke="currentColor"
		stroke-linecap="round"
		stroke-linejoin="round"
		aria-hidden="true"
	>
		<path d="M6.2 7.65L1.5 12L6.2 16.35" stroke-width="1.85" />
		<path d="M23.8 7.65L28.5 12L23.8 16.35" stroke-width="1.85" />
		<polygon points="15,5 21.06,8.5 21.06,15.5 15,19 8.94,15.5 8.94,8.5" stroke-width="1.75" />
		<path d="M8.94 8.5L15 12L21.06 8.5M15 12V19" stroke-width="1.75" />
	</svg>
{/snippet}

<div
	class={['wordmark', size === 'compact' && 'wordmark--compact', dev && 'wordmark--dev', className]}
	role="img"
	aria-label="SliderCAD"
>
	{#if size === 'compact'}
		{@render cubeSvg('h-4 w-auto shrink-0 text-brand')}
	{:else}
		<div
			class="flex h-14 w-14 shrink-0 items-center justify-center rounded-2xl border border-base-300 bg-base-200 shadow-sm"
		>
			{@render cubeSvg('w-10 h-auto text-brand')}
		</div>
	{/if}
	<div class="wordmark__text">
		<span class="wordmark__name">
			<span class="text-base-content">SLIDER</span><span class="text-brand">CAD</span>
		</span>
		<div class="wordmark__track">
			<div class="wordmark__fill"></div>
			<div class="wordmark__knob"></div>
		</div>
	</div>
</div>
