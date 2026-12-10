<script lang="ts">
	// GitHub's own branch and cloud icons: the branch is the one git users know, and
	// the cloud keeps its three-lobed outline at 12px where Lucide's does not.
	import OcticonCloud from '~icons/octicon/cloud-16';
	import OcticonGitBranch from '~icons/octicon/git-branch-16';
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
		{#if icon.kind === 'git'}
			<OcticonGitBranch class={className} role="img" aria-label={icon.title} />
		{:else}
			<OcticonCloud class={className} role="img" aria-label={icon.title} />
		{/if}
		{#if showUpdateDot && icon.updateAvailable}
			<span
				class="absolute -top-0.5 -right-0.5 badge h-1.5 w-1.5 border-0 p-0 badge-xs badge-warning"
				aria-hidden="true"
			></span>
		{/if}
	</span>
{/if}
