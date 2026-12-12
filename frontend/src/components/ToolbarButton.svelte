<script lang="ts">
	import type { Component } from 'svelte';
	import type { HTMLAttributes, SVGAttributes } from 'svelte/elements';
	import LucideExternalLink from '~icons/lucide/external-link';

	/**
	 * A small outlined text button for a list or panel header and for
	 * the actions under a list row (Update, Restore). Height,
	 * border and text size are --toolbar-button-* tokens. With `href` it renders a
	 * link that opens in a new tab; other attributes (`data-*`) pass through.
	 */
	interface Props extends Omit<HTMLAttributes<HTMLElement>, 'title' | 'onclick' | 'class'> {
		/** The visible text. */
		label: string;
		/** Tooltip and accessible name, when they should say more than the label. */
		title?: string;
		ariaLabel?: string;
		icon?: Component<SVGAttributes<SVGSVGElement>>;
		/**
		 * `primary` fills the button for a row's main action (Update, as on the
		 * Agent Skills screen); `warning` for the one action that confirms a warning.
		 */
		tone?: 'neutral' | 'primary' | 'warning';
		/** Rests faded until hovered, for a secondary action. */
		quiet?: boolean;
		disabled?: boolean;
		/** Makes this a link to an external page, for server mode where nothing opens it for us. */
		href?: string;
		/**
		 * Marks a button that leaves SliderCAD for a web page with a trailing
		 * external-link icon. On by default with `href`; pass it when `onclick`
		 * opens the page in the system browser instead.
		 */
		external?: boolean;
		onclick?: () => void;
	}

	let {
		label,
		title,
		ariaLabel,
		icon: Icon,
		tone = 'neutral',
		quiet = false,
		disabled = false,
		href,
		external = href !== undefined,
		onclick,
		...rest
	}: Props = $props();

	const TONE_CLASSES: Record<NonNullable<Props['tone']>, string> = {
		neutral: 'btn-ghost border-(--toolbar-button-border-color)',
		primary: 'btn-primary',
		warning: 'btn-warning',
	};
</script>

<svelte:element
	this={href ? 'a' : 'button'}
	type={href ? undefined : 'button'}
	{href}
	target={href ? '_blank' : undefined}
	rel={href ? 'noopener noreferrer' : undefined}
	{...rest}
	class="btn h-(--toolbar-button-height) min-h-(--toolbar-button-height) shrink-0 gap-1 px-(--toolbar-button-pad-x) text-(length:--toolbar-button-font-size) btn-xs [&_svg]:size-(--toolbar-button-icon-size) {TONE_CLASSES[
		tone
	]} {quiet ? 'opacity-(--toolbar-button-quiet-opacity) hover:opacity-100' : ''}"
	{title}
	aria-label={ariaLabel}
	disabled={href ? undefined : disabled}
	{onclick}
>
	{#if Icon}
		<Icon aria-hidden="true" />
	{/if}
	<span>{label}</span>
	{#if external}
		<LucideExternalLink aria-hidden="true" />
	{/if}
</svelte:element>
