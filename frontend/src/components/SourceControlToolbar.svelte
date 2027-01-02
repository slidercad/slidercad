<script lang="ts">
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import LucideGitBranch from '~icons/lucide/git-branch';
	import Badge from './Badge.svelte';
	import LibraryPicker from './LibraryPicker.svelte';

	/** The library the Source Control pane shows, whose menu has all that are in a repository, and its branch. */

	let status = $derived(sourceControl.status);
	let libraries = $derived(
		sourceControl.gitLibraries.map(({ library_id: id, library_name: name }) => ({ id, name })),
	);
	let name = $derived(status ? status.library_name || status.library_id : 'Choose a library');
	let branchUrl = $derived(status?.branch_url);
	let branchTitle = $derived(
		[
			status?.branch,
			status?.upstream && `tracks ${status.upstream}`,
			status?.remote,
			branchUrl && 'Click to open it on GitHub',
		]
			.filter(Boolean)
			.join('\n'),
	);
</script>

<div class="terminal-toolbar items-center">
	<LibraryPicker
		{libraries}
		selected={sourceControl.libraryId}
		value={name}
		title={status ? `Library: ${name}` : undefined}
		onPick={(id) => (sourceControl.selectedLibraryId = id)}
	/>
	{#if status?.branch}
		<span class="source-control__line" title={branchTitle}>
			<LucideGitBranch class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
			{#if branchUrl}
				<button
					type="button"
					class="source-control__branch link link-hover"
					aria-label="Open {status.branch} on GitHub"
					onclick={() => void sourceControl.openPage(branchUrl)}
				>
					{status.branch}
				</button>
			{:else}
				<span class="source-control__branch">{status.branch}</span>
			{/if}
		</span>
		{#if status.detached}
			<Badge tone="warning" title="No branch is checked out">Detached</Badge>
		{:else if status.unborn}
			<Badge title="This branch has no commits yet">Initial</Badge>
		{:else if !status.upstream}
			<Badge title="This branch tracks none on a remote">No upstream</Badge>
		{/if}
	{/if}
	{#if status?.read_only}
		<Badge title="SliderCAD will not change files in this library, except by a Pull">Read-only</Badge>
	{/if}
</div>
