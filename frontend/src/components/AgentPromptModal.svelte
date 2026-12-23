<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { agentSession } from '../lib/agentSession.svelte';
	import { editModelRequest, newModelRequest } from '../lib/agentRequests';
	import { AGENT_GUIDE_URL } from '../lib/agentSkills';
	import { copyText } from '../lib/clipboard';
	import { PANE_IDS } from '../lib/layout';
	import { studio } from '../lib/studioState.svelte';
	import DialogShell from './DialogShell.svelte';
	import DocLink from './DocLink.svelte';
	import FormField from './FormField.svelte';

	/**
	 * Asks the user's AI agent for a new model, or for a change to the one on screen. They say what they want,
	 * SliderCAD adds what the agent has to know, and they see all of it. It goes to the agent in the AI Agent
	 * pane, or by copying to one anywhere else.
	 */
	const hasAgentPane = PANE_IDS.includes('agent');
	let model = $derived(studio.agentPrompt?.model);
	let library = $derived(studio.config.libraries.find((l) => l.id === studio.agentPrompt?.libraryId));
	let agentName = $derived(agentSession.current?.label ?? 'AI Agent');
	let wish = $state('');
	let request = $derived(model ? editModelRequest(model, wish) : newModelRequest(library?.path ?? '', wish));
	let copied = $state(false);
	let copiedTimer: ReturnType<typeof setTimeout> | undefined;

	$effect(() => {
		if (!studio.agentPrompt) return;
		untrack(() => {
			wish = '';
			copied = false;
		});
	});

	function close(): void {
		studio.agentPrompt = null;
	}

	async function ask(): Promise<void> {
		const libraryId = library?.id;
		const text = request;
		close();
		await tick();
		// A dialog that closes gives up the focus a moment later, and then the terminal can have it.
		requestAnimationFrame(() => {
			if (libraryId) agentSession.ask(text, libraryId);
		});
	}

	async function copy(): Promise<void> {
		await copyText(request);
		copied = true;
		clearTimeout(copiedTimer);
		copiedTimer = setTimeout(() => (copied = false), 1500);
	}
</script>

<DialogShell
	open={library !== undefined}
	title="Ask {agentName}"
	subtitle={library ? `${model ? `A change to ${model.name}` : 'A new model'} in ${library.name || library.id}` : ''}
	width="w-[34rem]"
	draggable
	onclose={close}
>
	<div class="space-y-3 text-xs">
		<FormField label={model ? 'What should change' : 'The part'} for="agent-request-wish">
			<!-- svelte-ignore a11y_autofocus -->
			<textarea
				id="agent-request-wish"
				bind:value={wish}
				rows="4"
				autofocus
				placeholder={model
					? 'For example: make the walls thicker, and add a hole for a cable at the back.'
					: 'What it is, what it holds or attaches to, and its rough size. For example: a wall hook for a 25 mm broom handle, held by two M4 screws 40 mm apart.'}
				class="textarea-bordered textarea w-full text-xs leading-relaxed"></textarea>
		</FormField>
		<FormField label="What your agent is told">
			<p class="agent-request">{request}</p>
		</FormField>
		<p class="hint">
			{#if !hasAgentPane}
				Copy it into your AI agent, with SliderCAD's folder open there.
			{/if}
			First time? The <DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers installing the skill and what makes
			a good request.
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
				{copied ? 'Copied' : 'Copy'}
			</button>
			{#if hasAgentPane}
				<button
					type="button"
					class="btn btn-primary btn-sm"
					disabled={wish.trim() === ''}
					onclick={() => void ask()}
				>
					Ask {agentName}
				</button>
			{/if}
		</div>
	{/snippet}
</DialogShell>
