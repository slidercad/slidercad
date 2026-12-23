<script lang="ts">
	import { onMount } from 'svelte';
	import { modelPath, modelValues } from '../lib/agentInsert';
	import { agentSession } from '../lib/agentSession.svelte';
	import { changedParams } from '../lib/params';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideCircleStop from '~icons/lucide/circle-stop';
	import LucidePlus from '~icons/lucide/plus';
	import LucideTextCursorInput from '~icons/lucide/text-cursor-input';
	import AgentMenu from './AgentMenu.svelte';
	import AgentStart from './AgentStart.svelte';
	import Alert from './Alert.svelte';
	import IconButton from './IconButton.svelte';
	import Pane from './Pane.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The user's own AI agent, in a terminal. It starts when the user opens the pane, never because
	 * SliderCAD did, and then runs until they stop it or quit. Only the desktop app has this pane.
	 */

	let onScreen = $derived(workspaceLayout.isOnScreen('agent'));
	let session = $derived(agentSession.session);
	let ended = $derived(session !== null && !session.running && !agentSession.starting);
	let model = $derived(studio.modelLoading ? null : studio.activeModel);

	/** The terminal loads when the pane is first shown, and stays. */
	let Terminal = $state.raw<typeof import('./AgentTerminal.svelte').default>();
	let loadError = $state('');
	let mounted = false;

	$effect(() => {
		if (!onScreen || !studio.hasDesktop) return;
		if (!Terminal) void load();
	});

	async function load() {
		try {
			Terminal = (await import('./AgentTerminal.svelte')).default;
		} catch (err) {
			loadError = err instanceof Error ? err.message : String(err);
		}
	}

	// A pane that is on screen when SliderCAD starts was not opened by the user now, so nothing runs yet.
	$effect(() => {
		if (!onScreen) return;
		agentSession.unseen = false;
		if (mounted) agentSession.open();
	});
	onMount(() => {
		mounted = true;
	});

	function insertModel() {
		if (model && session) agentSession.insert(`${modelPath(model, session.library_id)} `);
	}

	function insertValues() {
		if (!model || !session) return;
		const changed = changedParams(studio.params, studio.presetDefaults);
		agentSession.insert(`${modelValues(modelPath(model, session.library_id), studio.selectedPreset, changed)} `);
	}

	let endedText = $derived.by(() => {
		if (!session) return '';
		if (session.stopped || session.exit_code === 0) return `${session.agent_label} has ended.`;
		return `${session.agent_label} ended with an error (code ${session.exit_code}).`;
	});
</script>

<Pane pane="agent" id="agent-pane">
	{#snippet actions()}
		{#if session}
			<IconButton
				label="New session"
				icon={LucidePlus}
				disabled={agentSession.starting}
				onclick={() => void agentSession.start(session.agent_id)}
			/>
			<IconButton
				label="Stop"
				icon={LucideCircleStop}
				disabled={!session.running}
				onclick={() => agentSession.stop()}
			/>
		{/if}
	{/snippet}
	{#snippet toolbar()}
		{#if session || agentSession.starting}
			<div class="agent-toolbar">
				<AgentMenu />
				<div class="agent-toolbar__inserts">
					<ToolbarButton
						label="Model"
						title="Insert model path"
						ariaLabel="Insert model path"
						icon={LucideTextCursorInput}
						disabled={!agentSession.running || !model}
						onclick={insertModel}
					/>
					<ToolbarButton
						label="Values"
						title="Insert values"
						ariaLabel="Insert values"
						icon={LucideTextCursorInput}
						disabled={!agentSession.running || !model || studio.activeModelIsScript}
						onclick={insertValues}
					/>
					<ToolbarButton
						label="New Model…"
						title="Ask for a new model"
						disabled={!agentSession.library}
						onclick={() => agentSession.library && studio.openAgentPrompt(agentSession.library.id)}
					/>
				</div>
			</div>
		{/if}
	{/snippet}
	{#if agentSession.error || loadError}
		<div class="nav-pane__notice">
			<Alert variant="error">{agentSession.error || loadError}</Alert>
		</div>
	{/if}
	{#if agentSession.offer && session?.running}
		<div class="nav-pane__notice">
			<Alert variant="info" onDismiss={() => (agentSession.offer = null)}>
				{#snippet action()}
					<ToolbarButton label="Insert" tone="primary" onclick={() => agentSession.insertOffer()} />
				{/snippet}
				Insert your request once {session.agent_label} is ready for it.
			</Alert>
		</div>
	{/if}
	{#if ended && session}
		<div class="nav-pane__notice">
			<Alert variant={session.stopped || session.exit_code === 0 ? 'info' : 'warning'}>
				{#snippet action()}
					{#if session.can_continue}
						<ToolbarButton
							label="Continue"
							title="Continue last session"
							onclick={() => void agentSession.start(session.agent_id, { resume: true })}
						/>
					{/if}
					<ToolbarButton
						label="New Session"
						tone="primary"
						onclick={() => void agentSession.start(session.agent_id)}
					/>
				{/snippet}
				{endedText}
			</Alert>
		</div>
	{/if}
	<div class="agent-terminal" class:agent-terminal--idle={!session}>
		{#if Terminal}
			<Terminal />
		{/if}
		{#if !session}
			<AgentStart />
		{/if}
	</div>
</Pane>
