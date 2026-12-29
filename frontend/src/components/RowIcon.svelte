<script lang="ts">
	import type { Component } from 'svelte';

	/**
	 * A bare status icon at the end of a list row, such as the read-only padlock or a
	 * problem marker. Counts and labels go in a RowBadge; status is an icon. Sized by
	 * the `--row-icon-*` tokens in styles.css.
	 */
	interface Props {
		icon: Component;
		/** Shown on hover and read out by a screen reader. */
		title: string;
		/** `muted` for quiet facts (read-only), `info` for one to notice, or a problem's colour. */
		tone?: 'muted' | 'info' | 'warning' | 'error';
	}

	let { icon: Icon, title, tone = 'muted' }: Props = $props();
</script>

<span class="inline-flex shrink-0" {title}>
	<Icon class="row-icon row-icon--{tone}" role="img" aria-label={title} />
</span>
