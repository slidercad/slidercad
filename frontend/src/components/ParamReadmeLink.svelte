<script lang="ts">
	import type { ReadmeLink } from '../lib/readmeParameters';
	import LucideBookOpen from '~icons/lucide/book-open';
	import InfoTooltip from './InfoTooltip.svelte';

	/** The book after a parameter's name, which opens the README where it explains that parameter. */
	interface Props {
		/** Where that is; without one there is no book. */
		link?: ReadmeLink;
		/** The parameter's name. */
		label: string;
		onOpen?: (link: ReadmeLink) => void;
	}

	let { link, label, onOpen }: Props = $props();
</script>

{#if link && onOpen}
	<InfoTooltip
		class="p-0.5 text-base-content/45 hover:text-base-content/90 focus-visible:text-base-content"
		text="Open the README"
		actionLabel="Open the README {link.headingId ? 'at' : 'for'} {label}"
		onAction={() => onOpen(link)}
	>
		<LucideBookOpen class="h-3 w-3" aria-hidden="true" />
	</InfoTooltip>
{/if}
