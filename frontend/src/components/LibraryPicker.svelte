<script lang="ts">
	import LucideLayers from '~icons/lucide/layers';
	import AgentPicker from './AgentPicker.svelte';
	import MenuItem from './MenuItem.svelte';

	/** The library a pane works in, at the top of the pane, with a menu to pick another. */
	interface Props {
		libraries: { id: string; name: string }[];
		/** The ID of the one in use, if there is one. */
		selected?: string;
		/** Its name, or what to say when there is none. */
		value: string;
		title?: string;
		/** What picking one does besides that. */
		itemTitle?: string;
		onPick: (id: string) => void;
	}

	let { libraries, selected, value, title, itemTitle, onPick }: Props = $props();
</script>

<AgentPicker icon={LucideLayers} label="Library" {value} {title}>
	{#each libraries as library (library.id)}
		<li>
			<MenuItem
				icon={LucideLayers}
				label={library.name || library.id}
				title={itemTitle}
				selected={library.id === selected}
				onclick={() => onPick(library.id)}
			/>
		</li>
	{/each}
</AgentPicker>
