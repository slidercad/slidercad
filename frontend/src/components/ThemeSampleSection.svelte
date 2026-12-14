<script lang="ts">
	import type { Snippet } from 'svelte';

	/** A titled block of a ThemeSample. */
	interface Props {
		title: string;
		children: Snippet;
	}

	let { title, children }: Props = $props();
</script>

<section class="theme-sample__section">
	<h3 class="theme-sample__title">{title}</h3>
	{@render children()}
</section>
