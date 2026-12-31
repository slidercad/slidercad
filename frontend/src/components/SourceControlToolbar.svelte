<script lang="ts">
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import LucideGitBranch from '~icons/lucide/git-branch';
	import LucideLayers from '~icons/lucide/layers';
	import AgentPicker from './AgentPicker.svelte';
	import Badge from './Badge.svelte';
	import MenuItem from './MenuItem.svelte';

	/** The library the Source Control pane shows, whose menu picks another when several are in a repository, and its branch. */

	let status = $derived(sourceControl.status);
	let libraries = $derived(sourceControl.gitLibraries);
	let name = $derived(status ? status.library_name || status.library_id : 'Choose a library');
	let branchTitle = $derived(
		[status?.branch, status?.upstream && `tracks ${status.upstream}`, status?.remote].filter(Boolean).join('\n'),
	);
</script>

<div class="terminal-toolbar items-center">
	{#if libraries.length > 1}
		<AgentPicker icon={LucideLayers} label="Library" value={name} title="Library: {name}">
			{#each libraries as library (library.library_id)}
				<li>
					<MenuItem
						icon={LucideLayers}
						label={library.library_name || library.library_id}
						selected={library.library_id === sourceControl.libraryId}
						onclick={() => (sourceControl.selectedLibraryId = library.library_id)}
					/>
				</li>
			{/each}
		</AgentPicker>
	{:else if status}
		<span class="source-control__library" title={name}>{name}</span>
	{/if}
	{#if status?.branch}
		<span class="source-control__line" title={branchTitle}>
			<LucideGitBranch class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
			<span class="source-control__branch">{status.branch}</span>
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
