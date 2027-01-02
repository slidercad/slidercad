<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { Copier } from '../lib/copier.svelte';
	import LucideCheck from '~icons/lucide/check';
	import LucideCopy from '~icons/lucide/copy';
	import Alert from './Alert.svelte';
	import FoldedText from './FoldedText.svelte';

	/** The details of a build of the open model, or of its failure or warning, over the bottom of the 3D view, with a button to copy them. */
	interface Props {
		variant: 'error' | 'warning' | 'info';
		title: string;
		/** The message in plain words, when it has been recognised. */
		summary?: string;
		message?: string;
		traceback?: string;
		/** What the model printed. */
		output?: string;
		/** Whether that is unfolded. Held by the caller, to outlast the build. */
		outputOpen?: boolean;
		/** Held by the caller, so that closing this does not forget what was just copied. */
		copier: Copier;
		onDismiss: () => void;
		children?: Snippet;
	}

	let {
		variant,
		title,
		summary,
		message = '',
		traceback,
		output,
		outputOpen = $bindable(false),
		copier,
		onDismiss,
		children,
	}: Props = $props();

	let text = $derived([message, traceback, output].filter(Boolean).join('\n\n'));
	let subject = $derived(variant === 'info' ? 'output' : variant);

	const DRAWER_CLASS = {
		error: 'max-h-72 border-error/30',
		warning: 'max-h-60 border-warning/40',
		info: 'max-h-72 border-info/30',
	};
	const COPY_CLASS = { error: 'hover:bg-error/15', warning: 'hover:bg-warning/15', info: 'hover:bg-info/15' };
</script>

<div class="status-drawer overflow-y-auto rounded-box border bg-base-100 shadow-lg {DRAWER_CLASS[variant]}">
	<Alert {variant} {title} class="rounded-box border-0 select-text" {onDismiss}>
		{#snippet action()}
			{#if text}
				<button
					type="button"
					class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-field p-0 text-current opacity-75 transition-colors hover:opacity-100 focus-visible:outline-offset-1 focus-visible:outline-current focus-visible:outline-solid {COPY_CLASS[
						variant
					]}"
					title={copier.copied ? 'Copied!' : `Copy ${subject}`}
					aria-label={copier.copied ? `Copied ${subject} to clipboard` : `Copy ${subject} to clipboard`}
					onclick={() => void copier.copy(text)}
				>
					{#if copier.copied}
						<LucideCheck class="h-3.5 w-3.5" aria-hidden="true" />
					{:else}
						<LucideCopy class="h-3.5 w-3.5" aria-hidden="true" />
					{/if}
				</button>
			{/if}
		{/snippet}
		{#if summary}
			<p class="select-text">{summary}</p>
		{/if}
		{#if message}
			<p class="font-mono break-words whitespace-pre-wrap select-text">{message}</p>
		{/if}
		{@render children?.()}
		{#if traceback}
			<FoldedText label="Show Python traceback" text={traceback} />
		{/if}
		{#if output}
			<FoldedText label="Show build output" text={output} bind:open={outputOpen} />
		{/if}
	</Alert>
</div>
