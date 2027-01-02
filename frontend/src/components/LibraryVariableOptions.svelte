<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { personalVariables, formatVariableValue } from '../lib/variables';
	import { libraryLinkDiff } from '../lib/paramDiff';
	import Alert from './Alert.svelte';
	import ParamDiffTable from './ParamDiffTable.svelte';

	let {
		links,
		add = $bindable(),
		disabled = false,
		onChange,
	}: {
		links: Record<string, string>;
		add: string[];
		disabled?: boolean;
		onChange?: () => void;
	} = $props();
	const candidates = $derived(personalVariables(links, studio.modelVariables));
	const rows = $derived(libraryLinkDiff(links, studio.modelVariables, add));

	function toggle(name: string, checked: boolean) {
		add = checked ? [...add, name] : add.filter((n) => n !== name);
		onChange?.();
	}
</script>

{#if candidates.length}
	<Alert variant="info" title="Add variables to the library">
		<p>For each unchecked variable the library gets the number and your link stays on this computer.</p>
		{#each candidates as variable (variable.name)}
			<label class="flex items-center gap-2">
				<input
					type="checkbox"
					class="checkbox checkbox-xs"
					{disabled}
					checked={add.includes(variable.name)}
					onchange={(e) => toggle(variable.name, e.currentTarget.checked)}
				/>
				Add {variable.name} ({formatVariableValue(variable)}) to the library
			</label>
		{/each}
	</Alert>
{/if}
{#if rows.length}
	<p class="hint">Your values → what the library will get</p>
	<ParamDiffTable {rows} />
{/if}
