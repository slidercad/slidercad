<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * The quiet badge at the end of a list row holding data: a count, or a short
	 * label such as "Script". Status (read-only, a problem) is a RowIcon instead.
	 * Styled by the `--row-badge-*` tokens in styles.css.
	 */
	interface Props {
		/** Hover text, e.g. "5 models". */
		title?: string;
		children: Snippet;
	}

	let { title, children }: Props = $props();
</script>

<span class="row-badge" {title}>{@render children()}</span>
