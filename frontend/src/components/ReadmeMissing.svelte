<script lang="ts">
	import { revealActionLabel } from '../lib/paths';
	import { studio } from '../lib/studioState.svelte';
	import LucideFolderOpen from '~icons/lucide/folder-open';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * Says how to add a README where there is none yet. `folder` is where it
	 * goes, as the user would find it; `revealPath` is shown in the file
	 * manager. A model kept as a loose file has nowhere for one until it gets a
	 * folder of its own, which `moveTo` names instead.
	 */
	interface Props {
		/** What the README would describe: "this model", "this library". */
		subject: string;
		folder?: string;
		revealPath?: string;
		/** For a loose model file: its current and its own-folder path. */
		moveTo?: { from: string; to: string };
	}

	let { subject, folder, revealPath, moveTo }: Props = $props();
</script>

<div class="space-y-2 text-xs">
	<p class="font-semibold">No README yet</p>
	{#if moveTo}
		<p class="hint">
			A README sits in a model's own folder. Move <code>{moveTo.from}</code> to <code>{moveTo.to}</code>, then add
			<code>README.md</code> beside it.
		</p>
	{:else}
		<p class="hint">
			Add a <code>README.md</code> to
			{#if folder}<span class="path-text">{folder}</span>{:else}its folder{/if}
			and it shows here. Use it to say what {subject} is for, how to use it and anything to know before printing.
		</p>
	{/if}
	<p class="hint">
		It is Markdown: relative links open the model or file they name, and images load from inside the library.
	</p>
	{#if studio.hasDesktop && revealPath}
		<ToolbarButton
			label={revealActionLabel(studio.os)}
			icon={LucideFolderOpen}
			onclick={() => void studio.revealPath(revealPath)}
		/>
	{/if}
</div>
