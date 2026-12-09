<script lang="ts">
	/** The one ✕ glyph: close a dialog or notice, or remove something from a list. */
	let { class: className = '' }: { class?: string } = $props();
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	class={className}
	viewBox="0 0 24 24"
	fill="none"
	stroke="currentColor"
	stroke-width="2"
	stroke-linecap="round"
	stroke-linejoin="round"
	aria-hidden="true"
>
	<path d="M18 6 6 18" />
	<path d="m6 6 12 12" />
</svg>
