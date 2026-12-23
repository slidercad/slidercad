<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { agentSession } from '../lib/agentSession.svelte';
	import { AGENT_GUIDE_URL, starterPrompt } from '../lib/agentSkills';
	import { copyText } from '../lib/clipboard';
	import { PANE_IDS } from '../lib/layout';
	import { studio } from '../lib/studioState.svelte';
	import DialogShell from './DialogShell.svelte';
	import DocLink from './DocLink.svelte';

	/**
	 * A first request for the user's AI agent to make a model in one library,
	 * shown in full so they can read it and describe their part first. It goes to
	 * the AI Agent pane's prompt, or by copying to an agent anywhere else.
	 */
	const hasAgentPane = PANE_IDS.includes('agent');
	let library = $derived(studio.config.libraries.find((l) => l.id === studio.agentPromptLibraryId));
	let prompt = $state('');
	let copied = $state(false);
	let copiedTimer: ReturnType<typeof setTimeout> | undefined;

	// Fresh text each time the dialog opens for a library.
	$effect(() => {
		const path = library?.path;
		if (path === undefined) return;
		untrack(() => {
			prompt = starterPrompt(path);
			copied = false;
		});
	});

	function close(): void {
		studio.agentPromptLibraryId = null;
	}

	async function ask(): Promise<void> {
		const libraryId = library?.id;
		close();
		await tick();
		// A dialog that closes gives up the focus a moment later, and then the terminal can have it.
		requestAnimationFrame(() => {
			if (libraryId) agentSession.ask(prompt, libraryId);
		});
	}

	async function copy(): Promise<void> {
		await copyText(prompt);
		copied = true;
		clearTimeout(copiedTimer);
		copiedTimer = setTimeout(() => (copied = false), 1500);
	}
</script>

<DialogShell
	open={library !== undefined}
	title="Ask AI Agent"
	subtitle={library ? `A new model in ${library.name || library.id}` : ''}
	width="w-[34rem]"
	draggable
	onclose={close}
>
	<div class="space-y-3 text-xs">
		<p class="opacity-80">
			{#if hasAgentPane}
				Describe your part in place of the brackets. Nothing is sent until you press Enter in the AI Agent pane.
			{:else}
				Paste this into your AI agent, with SliderCAD's folder open in it. Describe your part in place of the
				brackets, here or after pasting.
			{/if}
		</p>
		<textarea
			bind:value={prompt}
			rows="6"
			class="textarea-bordered textarea w-full text-xs leading-relaxed"
			aria-label="Prompt for your AI agent"></textarea>
		<p class="hint">
			First time? The <DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers installing the skill, which folder
			to open and what makes a good request.
		</p>
	</div>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" onclick={close}>Close</button>
			<button
				type="button"
				class="btn btn-sm {hasAgentPane ? 'btn-ghost' : 'btn-primary'}"
				onclick={() => void copy()}
			>
				{copied ? 'Copied' : 'Copy Prompt'}
			</button>
			{#if hasAgentPane}
				<button type="button" class="btn btn-primary btn-sm" onclick={() => void ask()}>
					Insert in AI Agent
				</button>
			{/if}
		</div>
	{/snippet}
</DialogShell>
