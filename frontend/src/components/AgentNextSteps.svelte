<script lang="ts">
	import { starterPrompt } from '../lib/agentSkills';
	import { copyText } from '../lib/clipboard';
	import PathInput from './PathInput.svelte';

	/**
	 * What to do in the AI agent once the skill is installed, shared by the setup
	 * wizard and Settings → AI Agents. Deliberately generic: agents rename their
	 * modes and menus faster than SliderCAD releases, so it names what to look for
	 * rather than where to click.
	 */
	interface Props {
		/** The library new models go in; empty when there is none yet. */
		folder: string;
		/** Id for the folder box, unique per dialog. */
		id: string;
	}

	let { folder, id }: Props = $props();

	let copied = $state<'folder' | 'prompt' | ''>('');
	let copiedTimer: ReturnType<typeof setTimeout> | undefined;

	async function copy(what: 'folder' | 'prompt', text: string): Promise<void> {
		await copyText(text);
		copied = what;
		clearTimeout(copiedTimer);
		copiedTimer = setTimeout(() => (copied = ''), 1500);
	}
</script>

<section class="space-y-2 text-xs" aria-labelledby="{id}-heading">
	<h3 id="{id}-heading" class="font-semibold">Then, in your AI agent</h3>
	<ol class="list-decimal space-y-1.5 ps-4">
		<li class="space-y-1">
			{#if folder}
				<span>Open the folder your new models go in:</span>
				<PathInput
					{id}
					label="Folder for new models"
					value={folder}
					readonly
					size="xs"
					actionLabel={copied === 'folder' ? 'Copied' : 'Copy'}
					onaction={() => void copy('folder', folder)}
				/>
			{:else}
				Open a library folder you can write to. Add one in <strong>Manage Libraries</strong> if you have none.
			{/if}
		</li>
		<li>
			Use its agent or coding mode, the one that can read and edit files on your computer. A plain chat can't see
			your folder or the skill.
		</li>
		<li>Choose a capable model, not a fast or budget one, when creating a new model.</li>
		<li>
			To check, ask <em>"Which SliderCAD skill do you have?"</em> It should name <code>slidercad-modeling</code>.
		</li>
	</ol>
	<div class="flex flex-wrap items-center gap-2">
		<button type="button" class="btn btn-sm" onclick={() => void copy('prompt', starterPrompt(folder))}>
			{copied === 'prompt' ? 'Copied' : 'Copy Starter Prompt'}
		</button>
		<span class="hint">A first request to paste into your agent; fill in the part in brackets.</span>
	</div>
</section>
