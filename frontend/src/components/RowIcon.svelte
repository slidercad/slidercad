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
		/** `muted` for quiet facts (read-only), or a problem's colour. */
		tone?: 'muted' | 'warning' | 'error';
		/** Extra class on the icon itself (for per-glyph optical sizing). */
		class?: string;
	}

	let { icon: Icon, title, tone = 'muted', class: className = '' }: Props = $props();
</script>

<span class="inline-flex shrink-0" {title}>
	<Icon class="row-icon row-icon--{tone} {className}" role="img" aria-label={title} />
</span>
