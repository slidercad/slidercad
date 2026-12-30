<script lang="ts">
	import { untrack } from 'svelte';
	import { scrollOffset } from '../lib/scrollOffset';
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideRefreshCw from '~icons/lucide/refresh-cw';
	import LucideTerminal from '~icons/lucide/terminal';
	import Alert from './Alert.svelte';
	import IconButton from './IconButton.svelte';
	import Pane from './Pane.svelte';
	import SourceControlBranch from './SourceControlBranch.svelte';
	import SourceControlChanges from './SourceControlChanges.svelte';
	import SourceControlCommitForm from './SourceControlCommitForm.svelte';
	import SourceControlHistory from './SourceControlHistory.svelte';
	import SourceControlToolbar from './SourceControlToolbar.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The git repository a library is in: its branch, changed files and latest commits, and the everyday
	 * actions. It runs the user's own git, and whatever that refuses is left to the terminal. Only the desktop
	 * app has this pane.
	 */

	const CLOCK_MS = 30_000;

	let status = $derived(sourceControl.status);
	let onScreen = $derived(workspaceLayout.isOnScreen('git'));
	let openLibraryId = $derived(studio.activeModel?.library_id ?? '');
	let actionError = $derived(
		sourceControl.actionError?.libraryId === sourceControl.libraryId ? sourceControl.actionError : null,
	);
	let readError = $derived(sourceControl.detailError || status?.error);
	let now = $state(Date.now());

	$effect(() => {
		const id = openLibraryId;
		untrack(() => sourceControl.followModel(id));
	});
	$effect(() => {
		if (onScreen && sourceControl.libraryId) untrack(() => void sourceControl.refreshDetail());
	});
	// Keeps what is said of times true while the pane is open.
	$effect(() => {
		if (!onScreen) return;
		now = Date.now();
		const timer = setInterval(() => (now = Date.now()), CLOCK_MS);
		return () => clearInterval(timer);
	});
</script>

{#snippet gitError(title: string, message: string, onDismiss?: () => void)}
	<Alert variant="error" {title} {onDismiss}>
		<div class="source-control__output">{message}</div>
		<ToolbarButton
			icon={LucideTerminal}
			label="Open Terminal"
			onclick={() => sourceControl.openInTerminal(sourceControl.libraryId)}
		/>
	</Alert>
{/snippet}

<Pane pane="git" id="source-control-pane">
	{#snippet actions()}
		<IconButton label="Refresh" onclick={() => void sourceControl.refresh()}>
			<LucideRefreshCw class={sourceControl.loadingDetail ? 'animate-spin' : ''} aria-hidden="true" />
		</IconButton>
		{#if status}
			<IconButton
				label="Open Terminal"
				title="Open a terminal in this library"
				icon={LucideTerminal}
				onclick={() => sourceControl.openInTerminal(sourceControl.libraryId)}
			/>
		{/if}
	{/snippet}
	{#snippet toolbar()}
		{#if sourceControl.gitLibraries.length > 0}
			<SourceControlToolbar />
		{/if}
	{/snippet}
	{#if !status}
		<div class="nav-pane__notice space-y-2">
			<p class="nav-pane__notice--text">
				{#if studio.activeModel}
					{studio.activeModel.library_name || openLibraryId} is not in a git repository.
				{:else}
					Open a model from a library in a git repository to see its changes here.
				{/if}
			</p>
			{#if sourceControl.gitLibraries.length > 0}
				<div class="source-control__buttons">
					{#each sourceControl.gitLibraries as library (library.library_id)}
						<ToolbarButton
							label="Show {library.library_name || library.library_id}"
							onclick={() => (sourceControl.selectedLibraryId = library.library_id)}
						/>
					{/each}
				</div>
			{/if}
		</div>
	{:else if !status.git_available}
		<div class="nav-pane__notice">
			<Alert variant="warning" title="Git not found">
				<p>
					This library is in a git repository, but git could not be found on your <code>PATH</code>. Install
					git, then try again.
				</p>
				<ToolbarButton label="Retry" onclick={() => void sourceControl.refresh()} />
			</Alert>
		</div>
	{:else}
		<div class="nav-pane__scroll nav-pane__sections flex-1 overflow-x-hidden" {@attach scrollOffset}>
			<div class="nav-pane__notice source-control__top">
				<SourceControlBranch {status} {now} />
				{#if actionError}
					{@render gitError(
						actionError.stage === 'push'
							? 'Pull succeeded, but Push failed.'
							: 'Git could not finish this.',
						actionError.message,
						() => (sourceControl.actionError = null),
					)}
				{/if}
				{#if readError}
					{@render gitError('Git could not read this repository.', readError)}
				{/if}
				{#if status.read_only}
					<p class="hint">
						This library is read-only, so you can look at its changes, Fetch and Pull. To commit and push,
						unlock it in
						<button
							type="button"
							class="link"
							onclick={() => studio.openManageLibraries(sourceControl.libraryId)}
						>
							Manage Libraries
						</button>.
					</p>
				{:else if !readError}
					<SourceControlCommitForm />
				{/if}
			</div>
			{#if !readError}
				<SourceControlChanges {status} />
				<SourceControlHistory {now} />
			{/if}
		</div>
	{/if}
</Pane>
