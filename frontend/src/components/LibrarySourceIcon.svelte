<script lang="ts">
	import { librarySourceIcon } from '../lib/libraryStatus';
	import type { LibraryStatus } from '../lib/types';

	interface Props {
		status: LibraryStatus | undefined;
		/** Size and opacity, matched to the padlock it sits beside. */
		class?: string;
		/** Adds a dot when an update is available (the Explorer; Manage Libraries says it in words). */
		showUpdateDot?: boolean;
	}

	let { status, class: className = 'h-3 w-3', showUpdateDot = false }: Props = $props();

	let icon = $derived(librarySourceIcon(status));
</script>

{#if icon}
	<span class="relative inline-flex shrink-0 items-center" title={icon.title}>
		<svg
			xmlns="http://www.w3.org/2000/svg"
			class={className}
			fill="none"
			viewBox="0 0 24 24"
			stroke="currentColor"
			stroke-width="2"
			stroke-linecap="round"
			stroke-linejoin="round"
			role="img"
			aria-label={icon.title}
		>
			{#if icon.kind === 'git'}
				<line x1="6" x2="6" y1="3" y2="15" />
				<circle cx="18" cy="6" r="3" />
				<circle cx="6" cy="18" r="3" />
				<path d="M18 9a9 9 0 0 1-9 9" />
			{:else}
				<path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z" />
			{/if}
		</svg>
		{#if showUpdateDot && icon.updateAvailable}
			<span
				class="absolute -top-0.5 -right-0.5 badge h-1.5 w-1.5 border-0 p-0 badge-xs badge-warning"
				aria-hidden="true"
			></span>
		{/if}
	</span>
{/if}
