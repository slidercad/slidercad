<script lang="ts">
	// GitHub's own branch icon, the one git users know. The cloud is Tabler's: Lucide's
	// has two lobes, and Tabler's three-lobed cloud pairs with the Download buttons' icon.
	import TablerCloud from '~icons/tabler/cloud';
	import OcticonGitBranch from '~icons/octicon/git-branch-16';
	import { librarySourceIcon } from '../lib/libraryStatus';
	import type { LibraryStatus } from '../lib/types';
	import NoticeDot from './NoticeDot.svelte';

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
		{#if icon.kind === 'git'}
			<OcticonGitBranch class={className} role="img" aria-label={icon.title} />
		{:else}
			<TablerCloud class="{className} library-source-icon__cloud" role="img" aria-label={icon.title} />
		{/if}
		{#if showUpdateDot && icon.updateAvailable}
			<NoticeDot />
		{/if}
	</span>
{/if}
