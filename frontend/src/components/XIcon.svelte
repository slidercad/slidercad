<script lang="ts">
	import LucideX from '~icons/lucide/x';
	import type { SVGAttributes } from 'svelte/elements';

	/** The one ✕ glyph: close a dialog or notice, or remove something from a list. */
	let props: SVGAttributes<SVGSVGElement> = $props();
</script>

<LucideX aria-hidden="true" {...props} />
