<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { agentSession } from '../lib/agentSession.svelte';
	import { newModelRequest, openModelRequest } from '../lib/agentRequests';
	import { AGENT_GUIDE_URL } from '../lib/agentSkills';
	import { Copier } from '../lib/copier.svelte';
	import { PANE_IDS } from '../lib/layout';
	import { studio } from '../lib/studioState.svelte';
	import { submitOnCtrlEnter } from '../lib/submitShortcut';
	import { formatSelectionChip, formatSelectionDetails } from '../lib/viewportSelection';
	import LucideSlash from '~icons/lucide/slash';
	import LucideSquare from '~icons/lucide/square';
	import DialogShell from './DialogShell.svelte';
	import DocLink from './DocLink.svelte';
	import FormField from './FormField.svelte';
	import IconButton from './IconButton.svelte';
	import XIcon from './XIcon.svelte';

	/**
	 * Asks the user's AI agent either for a new model or to change the open one. They say what they want,
	 * SliderCAD adds what the agent has to know (including any viewport face/edge selection), and they see all
	 * of it. It goes to the agent in the AI Agent pane, or by copying to one anywhere else.
	 */
	const formId = $props.id();
	const hasAgentPane = PANE_IDS.includes('agent');
	let prompt = $derived(studio.agentPrompt);
	let isOpenModel = $derived(prompt?.kind === 'open-model');
	let library = $derived(studio.config.libraries.find((l) => l.id === prompt?.libraryId));
	let openModel = $derived(
		prompt?.kind === 'open-model'
			? (studio.models.find((m) => m.id === prompt.modelId)
					?? (studio.activeModel?.id === prompt.modelId ? studio.activeModel : null))
			: null,
	);
	let modelReadOnly = $derived(Boolean(openModel && studio.readOnlyLibraryIds.has(openModel.library_id)));
	let targetFolder = $derived(modelReadOnly ? studio.writableLibraries[0]?.path : undefined);
	let selection = $derived(isOpenModel && openModel?.id === studio.activeModelId ? studio.selectedElement : null);
	let showPartName = $derived(studio.renderParts.length > 1 || Boolean(selection?.reference));
	let isOpen = $derived(isOpenModel ? openModel !== null : library !== undefined);
	let agentName = $derived(agentSession.current?.label ?? 'AI Agent');
	let wish = $state('');
	let request = $derived.by(() => {
		if (isOpenModel && openModel) {
			return openModelRequest({
				modelName: openModel.name,
				modelPath: openModel.path,
				wish,
				selection,
				readOnly: modelReadOnly,
				targetFolder,
			});
		}
		return newModelRequest(library?.path ?? '', wish);
	});
	let subtitle = $derived.by(() => {
		if (isOpenModel && openModel) {
			const detail = openModel.rel_path || openModel.path;
			return detail ? `${openModel.name} · ${detail}` : openModel.name;
		}
		return library ? `A new model in ${library.name || library.id}` : '';
	});
	let fieldLabel = $derived(isOpenModel ? 'What to change' : 'The part');
	let placeholder = $derived.by(() => {
		if (!isOpenModel) {
			return 'What it is, what it holds or attaches to, and its rough size. For example: a wall hook for a 25 mm broom handle, held by two M4 screws 40 mm apart.';
		}
		if (selection) {
			return 'Describe what to change on this face or edge. For example: make this wall 2 mm thicker, or add a 1 mm chamfer here.';
		}
		return 'Describe what to change in this model. For example: add M4 mounting holes 40 mm apart, or round the outer corners.';
	});
	const copier = new Copier();
	let copyLabel = $derived(copier.copied ? 'Copied' : 'Copy');

	$effect(() => {
		if (!studio.agentPrompt) return;
		untrack(() => {
			wish = '';
			copier.reset();
		});
	});

	function close(): void {
		studio.agentPrompt = null;
	}

	async function ask(): Promise<void> {
		const libraryId = prompt?.libraryId ?? library?.id ?? openModel?.library_id;
		const text = request;
		close();
		await tick();
		// A dialog that closes gives up the focus a moment later, and then the terminal can have it.
		requestAnimationFrame(() => {
			if (libraryId) agentSession.ask(text, libraryId);
		});
	}

	/** The main button: asks the agent here, or copies the request for one somewhere else. */
	function handleSubmit(e: SubmitEvent): void {
		e.preventDefault();
		void (hasAgentPane ? ask() : copier.copy(request));
	}
</script>

<DialogShell open={isOpen} title="Ask {agentName}" {subtitle} width="w-[34rem]" draggable onclose={close}>
	<form id={formId} class="space-y-3 text-xs" onsubmit={handleSubmit}>
		{#if selection}
			<div class="agent-selection-bar" role="status">
				<span class="agent-selection-bar__label" title={formatSelectionDetails(selection)}>
					{#if selection.kind === 'face'}
						<LucideSquare class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
					{:else}
						<LucideSlash class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
					{/if}
					<span class="truncate">{formatSelectionChip(selection, showPartName)}</span>
				</span>
				<IconButton label="Clear selection" icon={XIcon} onclick={() => studio.clearSelection()} />
			</div>
		{/if}
		<FormField label={fieldLabel} for="agent-request-wish">
			<!-- svelte-ignore a11y_autofocus -->
			<textarea
				id="agent-request-wish"
				bind:value={wish}
				rows="4"
				onkeydown={submitOnCtrlEnter}
				autofocus
				{placeholder}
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
	</form>

	{#snippet footer()}
		<div class="flex justify-end gap-2">
			<button type="button" class="btn btn-ghost btn-sm" onclick={close}>Close</button>
			{#if hasAgentPane}
				<button type="button" class="btn btn-ghost btn-sm" onclick={() => void copier.copy(request)}>
					{copyLabel}
				</button>
				<button type="submit" form={formId} class="btn btn-primary btn-sm" disabled={wish.trim() === ''}>
					Ask {agentName}
				</button>
			{:else}
				<button type="submit" form={formId} class="btn btn-primary btn-sm">{copyLabel}</button>
			{/if}
		</div>
	{/snippet}
</DialogShell>
