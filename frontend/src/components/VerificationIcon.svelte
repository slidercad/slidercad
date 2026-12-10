<script lang="ts">
	import type { VerificationStatus } from '../lib/types';
	import { getVerificationMeta } from '../lib/verification';
	import LucideCircleCheckBig from '~icons/lucide/circle-check-big';
	import LucideCircleQuestionMark from '~icons/lucide/circle-question-mark';
	import LucideCircleX from '~icons/lucide/circle-x';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';

	interface Props {
		status: VerificationStatus;
		class?: string;
		inheritColor?: boolean;
	}

	let { status, class: className = 'h-3.5 w-3.5', inheritColor = false }: Props = $props();

	const colorClass = $derived(inheritColor ? '' : getVerificationMeta(status).iconClass);
</script>

{#if status === 'verified'}
	<LucideCircleCheckBig class="{className} {colorClass} shrink-0" aria-hidden="true" />
{:else if status === 'usable'}
	<LucideTriangleAlert class="{className} {colorClass} shrink-0" aria-hidden="true" />
{:else if status === 'unusable'}
	<LucideCircleX class="{className} {colorClass} shrink-0" aria-hidden="true" />
{:else}
	<LucideCircleQuestionMark class="{className} {colorClass} shrink-0" aria-hidden="true" />
{/if}
