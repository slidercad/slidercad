<script lang="ts">
	import type { Copier } from '../lib/copier.svelte';
	import LucideCheck from '~icons/lucide/check';
	import LucideCopy from '~icons/lucide/copy';
	import Alert from './Alert.svelte';
	import PythonTraceback from './PythonTraceback.svelte';

	/** The details of the open model's failure or warning, above the status bar, with a button to copy them. */
	interface Props {
		variant: 'error' | 'warning';
		title: string;
		/** The message in plain words, when it has been recognised. */
		summary?: string;
		message: string;
		traceback?: string;
		/** Held by the caller, so that closing this does not forget what was just copied. */
		copier: Copier;
		onDismiss: () => void;
	}

	let { variant, title, summary, message, traceback, copier, onDismiss }: Props = $props();

	let text = $derived(traceback ? `${message}\n\n${traceback}` : message);

	const DRAWER_CLASS = { error: 'max-h-72 border-error/30', warning: 'max-h-60 border-warning/40' };
	const COPY_CLASS = { error: 'hover:bg-error/15', warning: 'hover:bg-warning/15' };
</script>

<div
	class="status-drawer absolute right-2 bottom-full left-2 z-20 overflow-y-auto rounded-box border bg-base-100 shadow-lg {DRAWER_CLASS[
		variant
	]}"
>
	<Alert {variant} {title} class="rounded-box border-0 select-text" {onDismiss}>
		{#snippet action()}
			<button
				type="button"
				class="inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-field p-0 text-current opacity-75 transition-colors hover:opacity-100 focus-visible:outline-offset-1 focus-visible:outline-current focus-visible:outline-solid {COPY_CLASS[
					variant
				]}"
				title={copier.copied ? 'Copied!' : `Copy ${variant}`}
				aria-label={copier.copied ? `Copied ${variant} to clipboard` : `Copy ${variant} to clipboard`}
				onclick={() => void copier.copy(text)}
			>
				{#if copier.copied}
					<LucideCheck class="h-3.5 w-3.5" aria-hidden="true" />
				{:else}
					<LucideCopy class="h-3.5 w-3.5" aria-hidden="true" />
				{/if}
			</button>
		{/snippet}
		{#if summary}
			<p class="select-text">{summary}</p>
		{/if}
		<p class="font-mono break-words whitespace-pre-wrap select-text">{message}</p>
		{#if traceback}
			<PythonTraceback {traceback} />
		{/if}
	</Alert>
</div>
