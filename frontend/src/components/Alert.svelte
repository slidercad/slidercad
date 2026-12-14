<script lang="ts">
	import { toneTextClass } from '../lib/toneText';
	import XIcon from './XIcon.svelte';
	import type { Snippet } from 'svelte';
	import LucideBookOpen from '~icons/lucide/book-open';
	import LucideCircleAlert from '~icons/lucide/circle-alert';
	import LucideCircleCheckBig from '~icons/lucide/circle-check-big';
	import LucideInfo from '~icons/lucide/info';
	import LucideLightbulb from '~icons/lucide/lightbulb';
	import LucideSparkles from '~icons/lucide/sparkles';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';

	export type AlertVariant = 'primary' | 'secondary' | 'accent' | 'info' | 'success' | 'warning' | 'error';

	interface Props {
		variant: AlertVariant;
		title?: string;
		id?: string;
		role?: 'alert' | 'status';
		compact?: boolean;
		soft?: boolean;
		onDismiss?: () => void;
		action?: Snippet;
		class?: string;
		children?: Snippet;
	}

	let {
		variant,
		title,
		id,
		role,
		compact = false,
		soft = true,
		onDismiss,
		action,
		class: className = '',
		children,
	}: Props = $props();

	// daisyUI has no alert-primary, alert-secondary or alert-accent; these authored classes in
	// styles.css set the same variables alert-info does.
	const VARIANT_CLASSES: Record<AlertVariant, string> = {
		primary: 'alert--primary',
		secondary: 'alert--secondary',
		accent: 'alert--accent',
		info: 'alert-info',
		success: 'alert-success',
		warning: 'alert-warning',
		error: 'alert-error',
	};

	const VARIANT_HOVER_CLASSES: Record<AlertVariant, string> = {
		primary: 'hover:bg-primary/15',
		secondary: 'hover:bg-secondary/15',
		accent: 'hover:bg-accent/15',
		info: 'hover:bg-info/15',
		success: 'hover:bg-success/15',
		warning: 'hover:bg-warning/15',
		error: 'hover:bg-error/15',
	};

	const resolvedRole = $derived(role ?? (variant === 'error' ? 'alert' : 'status'));
	const iconSizeClass = 'h-3.5 w-3.5';
	const basePaddingClass = $derived(compact ? 'py-1.5! px-2! text-2xs!' : 'py-2! px-2.5! text-xs!');
	const iconBtnClass = $derived(
		`inline-flex items-center justify-center rounded-field h-6 w-6 p-0 text-current opacity-75 hover:opacity-100 ${VARIANT_HOVER_CLASSES[variant]} transition-colors cursor-pointer focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-current shrink-0`,
	);
</script>

{#snippet alertIcon()}
	{#if variant === 'primary'}
		<LucideLightbulb class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{:else if variant === 'secondary'}
		<LucideBookOpen class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{:else if variant === 'accent'}
		<LucideSparkles class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{:else if variant === 'info'}
		<LucideInfo class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{:else if variant === 'success'}
		<LucideCircleCheckBig class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{:else if variant === 'warning'}
		<LucideTriangleAlert class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{:else}
		<LucideCircleAlert class="{iconSizeClass} shrink-0" aria-hidden="true" />
	{/if}
{/snippet}

{#snippet dismissButton()}
	{#if onDismiss}
		<button
			type="button"
			class={iconBtnClass}
			title="Dismiss"
			aria-label="Dismiss notification"
			onclick={onDismiss}
		>
			<XIcon class="h-3.5 w-3.5" />
		</button>
	{/if}
{/snippet}

{#if title}
	<div
		{id}
		role={resolvedRole}
		class="alert {VARIANT_CLASSES[variant]} {soft ? 'alert-soft' : ''} {toneTextClass(
			variant,
			soft,
		)} flex! w-full items-start! gap-1.5! {basePaddingClass} {className}"
	>
		<span class="mt-[1px] shrink-0">{@render alertIcon()}</span>
		<div class="min-w-0 flex-1 space-y-0.5">
			<div class="flex items-start justify-between gap-2">
				<span class="min-w-0 flex-1 leading-snug font-semibold">{title}</span>
				{#if action || onDismiss}
					<div class="-my-0.5 ml-auto flex shrink-0 items-center gap-1">
						{@render action?.()}
						{@render dismissButton()}
					</div>
				{/if}
			</div>
			{#if children}
				<div class="w-full space-y-1.5 text-2xs leading-snug opacity-90">
					{@render children()}
				</div>
			{/if}
		</div>
	</div>
{:else}
	<div
		{id}
		role={resolvedRole}
		class="alert {VARIANT_CLASSES[variant]} {soft ? 'alert-soft' : ''} {toneTextClass(
			variant,
			soft,
		)} flex! w-full items-start! gap-1.5! {basePaddingClass} {className}"
	>
		<span class="mt-[1px] shrink-0">{@render alertIcon()}</span>
		<div class="min-w-0 flex-1 leading-snug">
			{@render children?.()}
		</div>
		{#if action || onDismiss}
			<div class="-my-0.5 ml-auto flex shrink-0 items-center gap-1">
				{@render action?.()}
				{@render dismissButton()}
			</div>
		{/if}
	</div>
{/if}
