<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLAttributes } from 'svelte/elements';
	import { toneTextClass } from '../lib/toneText';
	import type { BadgeSize, BadgeTone, BadgeVariant } from '../lib/types';

	/**
	 * Every badge in the app. The defaults (soft, xs, no colour) are the house
	 * style; pass `variant`, `tone` or `size` only to depart from it on purpose.
	 */
	interface Props extends Omit<HTMLAttributes<HTMLSpanElement>, 'class'> {
		tone?: BadgeTone;
		variant?: BadgeVariant;
		size?: BadgeSize;
		/** Extra classes for this one badge, e.g. `font-mono`. */
		class?: string;
		children: Snippet;
	}

	let { tone = 'base', variant = 'soft', size = 'xs', class: className = '', children, ...rest }: Props = $props();

	const TONE_CLASS: Record<BadgeTone, string> = {
		base: '',
		neutral: 'badge-neutral',
		primary: 'badge-primary',
		secondary: 'badge-secondary',
		accent: 'badge-accent',
		info: 'badge-info',
		success: 'badge-success',
		warning: 'badge-warning',
		error: 'badge-error',
	};
	const VARIANT_CLASS: Record<BadgeVariant, string> = {
		soft: 'badge-soft',
		solid: '',
		outline: 'badge-outline',
		ghost: 'badge-ghost',
		dash: 'badge-dash',
	};
	// Compact sizes read tokens from styles.css; as utilities they override badge-xs.
	const SIZE_CLASS: Record<BadgeSize, string> = {
		xs: 'badge-xs',
		compact:
			'badge-xs h-(--badge-compact-height) px-(--badge-compact-pad-x) text-(length:--badge-compact-font-size)',
	};
</script>

<span
	class="badge shrink-0 {SIZE_CLASS[size]} {VARIANT_CLASS[variant]} {TONE_CLASS[tone]} {toneTextClass(
		tone,
		variant === 'soft' || variant === 'outline' || variant === 'dash',
	)} {className}"
	{...rest}
>
	{@render children()}
</span>
