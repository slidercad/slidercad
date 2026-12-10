<script lang="ts">
	import LucideX from '~icons/lucide/x';
	/** The one ✕ glyph: close a dialog or notice, or remove something from a list. */
	let { class: className = '' }: { class?: string } = $props();
</script>

<LucideX class={className} aria-hidden="true" />
