<script lang="ts">
	import LucideTrash from '~icons/lucide/trash';
	/** The one trash glyph: delete something whose content is lost. */
	let { class: className = '' }: { class?: string } = $props();
</script>

<LucideTrash class={className} aria-hidden="true" />
