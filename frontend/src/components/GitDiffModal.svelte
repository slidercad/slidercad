<script lang="ts">
	import { pathBasename } from '../lib/paths';
	import { parseUnifiedDiff, statusMeta } from '../lib/sourceControl';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import Alert from './Alert.svelte';
	import Badge from './Badge.svelte';
	import DialogShell from './DialogShell.svelte';

	/** What changed in one file since the last commit, to read only. */

	let change = $derived(sourceControl.diffTarget?.change);
	let meta = $derived(change && statusMeta(change.status));
	let data = $derived(sourceControl.diffData);
	let lines = $derived(parseUnifiedDiff(data?.diff ?? ''));
</script>

<DialogShell
	open={sourceControl.diffOpen}
	title={change ? pathBasename(change.path) : 'Changes'}
	subtitle={sourceControl.diffTarget?.libraryName}
	subtitleMono={change?.orig_path ? `${change.orig_path} → ${change.path}` : change?.path}
	width="w-[52rem]"
	draggable
	resizable
	storageKey="git-diff"
	onclose={() => sourceControl.closeDiff()}
>
	{#if meta}
		<div class="mb-2 shrink-0"><Badge tone={meta.tone}>{meta.label}</Badge></div>
	{/if}
	{#if sourceControl.diffLoading}
		<p class="flex items-center gap-2 text-xs" role="status">
			<span class="loading loading-xs loading-spinner"></span>
			Loading changes…
		</p>
	{:else if sourceControl.diffError}
		<Alert variant="error">{sourceControl.diffError}</Alert>
	{:else if data?.binary}
		<p class="hint">Binary file — diff not shown</p>
	{:else if lines.length === 0}
		<p class="hint">No changes to show</p>
	{:else}
		{#if data?.truncated}
			<Alert variant="info" compact class="mb-2 shrink-0">Diff truncated to the first 512 KiB</Alert>
		{/if}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex (so that the keyboard can scroll it) -->
		<div class="git-diff" role="region" aria-label="Changed lines" tabindex="0">
			<div class="git-diff__lines">
				{#each lines as line, i (i)}
					<div class="git-diff__line git-diff__line--{line.kind}">
						<span class="git-diff__number">{line.oldLine}</span>
						<span class="git-diff__number">{line.newLine}</span>
						<span class="git-diff__text">{line.text}</span>
					</div>
				{/each}
			</div>
		</div>
	{/if}
</DialogShell>
