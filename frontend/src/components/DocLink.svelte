<script lang="ts">
	import type { Snippet } from 'svelte';
	import * as api from '../lib/api';
	import { studio } from '../lib/studioState.svelte';
	import LucideExternalLink from '~icons/lucide/external-link';

	/**
	 * An inline link to one of SliderCAD's guides. The desktop app opens it in
	 * the user's browser (only docs links are allowed there); a browser follows
	 * it itself.
	 */
	interface Props {
		href: string;
		children: Snippet;
	}

	let { href, children }: Props = $props();

	let error = $state('');

	async function open(): Promise<void> {
		error = '';
		try {
			await api.openExternalUrl(href);
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	}
</script>

{#if studio.hasDesktop}
	<button type="button" class="inline-flex link items-center gap-0.5" onclick={() => void open()}>
		{@render children()}<LucideExternalLink class="size-3" aria-hidden="true" />
	</button>
{:else}
	<a class="inline-flex link items-center gap-0.5" {href} target="_blank" rel="noopener noreferrer">
		{@render children()}<LucideExternalLink class="size-3" aria-hidden="true" />
	</a>
{/if}
{#if error}
	<span class="hint hint--error">{error}</span>
{/if}
