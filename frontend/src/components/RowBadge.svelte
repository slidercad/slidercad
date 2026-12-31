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
		/** Colours a badge that says what state something is in, such as a file's in git. */
		tone?: 'warning' | 'success' | 'error' | 'info';
		children: Snippet;
	}

	let { title, tone, children }: Props = $props();
</script>

<span class="row-badge {tone ? `row-badge--${tone}` : ''}" {title}>{@render children()}</span>
