<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import * as api from '../lib/api';
	import { studio } from '../lib/studioState.svelte';
	import type { Library, ResolvedLibrarySource } from '../lib/types';
	import Alert from './Alert.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * Asks before installing a library from GitHub. It looks up the latest commit
	 * first and installs exactly that one, so what the user approves is what runs.
	 */
	interface Props {
		/** A GitHub repository: owner/repo or its github.com address. */
		source: string;
		/** Set while something else in the dialog is busy. */
		disabled?: boolean;
		oninstalled?: (library: Library) => void;
		onclose: () => void;
		/** Reports a download in progress, so the dialog can refuse to close mid-way. */
		onbusychange?: (busy: boolean) => void;
	}

	let { source, disabled = false, oninstalled, onclose, onbusychange }: Props = $props();

	let resolved = $state<ResolvedLibrarySource | null>(null);
	let stage = $state<'resolving' | 'ready' | 'installing'>('resolving');
	let error = $state('');

	$effect(() => {
		const working = stage === 'installing';
		untrack(() => onbusychange?.(working));
		return () => untrack(() => onbusychange?.(false));
	});

	onMount(async () => {
		try {
			resolved = await api.resolveLibrarySource(source);
			stage = 'ready';
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	});

	function commitDate(iso: string | undefined): string {
		if (!iso) return '';
		const d = new Date(iso);
		return Number.isNaN(d.getTime()) ? '' : `, published ${d.toLocaleDateString()},`;
	}

	async function install(target: ResolvedLibrarySource): Promise<void> {
		error = '';
		stage = 'installing';
		try {
			const resp = await studio.installLibrary({ source: target.source, commit: target.commit });
			if (!resp.ok || !resp.library) {
				error = resp.error || 'The library was not installed.';
				stage = 'ready';
				return;
			}
			oninstalled?.(resp.library);
			onclose();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
			stage = 'ready';
		}
	}
</script>

{#if resolved}
	{@const target = resolved}
	<Alert variant="warning" title="Download {target.source}?" onDismiss={stage === 'installing' ? undefined : onclose}>
		<!-- Laid out like a row's notice: the text, with its one button at the right. -->
		<div class="flex items-center gap-2">
			<p class="min-w-0 flex-1">
				Downloads the latest version{commitDate(target.commit_date)} and adds it as a read-only library. A library
				is Python code that runs with your permissions whenever SliderCAD builds its models, so install only libraries
				you trust.
			</p>
			<ToolbarButton
				label={stage === 'installing' ? 'Downloading…' : 'Download'}
				tone="warning"
				disabled={disabled || stage !== 'ready'}
				onclick={() => void install(target)}
			/>
		</div>
	</Alert>
{:else if !error}
	<p class="hint">Looking up {source} on GitHub…</p>
{/if}
{#if error}
	<Alert variant="error" compact onDismiss={onclose}>{error}</Alert>
{/if}
