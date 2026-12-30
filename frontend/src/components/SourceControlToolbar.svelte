<script lang="ts">
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import LucideLayers from '~icons/lucide/layers';
	import AgentPicker from './AgentPicker.svelte';
	import Badge from './Badge.svelte';
	import MenuItem from './MenuItem.svelte';

	/** The library the Source Control pane shows, whose menu picks another when several are in a repository. */

	let status = $derived(sourceControl.status);
	let libraries = $derived(sourceControl.gitLibraries);
	let name = $derived(status ? status.library_name || status.library_id : 'Choose a library');
</script>

<div class="terminal-toolbar items-center">
	{#if libraries.length > 1}
		<AgentPicker icon={LucideLayers} label="Library" value={name}>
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
		<span class="source-control__library">{name}</span>
		<Badge class="font-mono">{status.branch}</Badge>
	{/if}
	{#if status?.read_only}
		<Badge title="SliderCAD will not change files in this library, except by a Pull">Read-only</Badge>
	{/if}
</div>
