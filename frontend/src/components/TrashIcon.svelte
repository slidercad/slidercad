<script lang="ts">
	import LucideTrash from '~icons/lucide/trash';
	import type { SVGAttributes } from 'svelte/elements';

	/** The one trash glyph: delete something whose content is lost. */
	let props: SVGAttributes<SVGSVGElement> = $props();
</script>

<LucideTrash aria-hidden="true" {...props} />
