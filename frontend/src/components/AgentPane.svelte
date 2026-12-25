<script lang="ts">
	import { onMount } from 'svelte';
	import { agentSession } from '../lib/agentSession.svelte';
	import { errorMessage } from '../lib/errors';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideCircleStop from '~icons/lucide/circle-stop';
	import LucidePlus from '~icons/lucide/plus';
	import AgentMenu from './AgentMenu.svelte';
	import AgentSkillNotice from './AgentSkillNotice.svelte';
	import AgentStart from './AgentStart.svelte';
	import Alert from './Alert.svelte';
	import IconButton from './IconButton.svelte';
	import Pane from './Pane.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The user's own AI agent, in a terminal. It starts when the user opens the pane, never because
	 * SliderCAD did, and then runs until they stop it or quit. Only the desktop app has this pane.
	 */

	let onScreen = $derived(workspaceLayout.isOpen('agent'));
	let session = $derived(agentSession.session);
	let ended = $derived(session !== null && !session.running && !agentSession.starting);
	let model = $derived(studio.modelLoading ? null : studio.activeModel);

	/** The terminal loads when the pane is first shown or a request is written, which names the agent. It stays. */
	let Terminal = $state.raw<typeof import('./AgentTerminal.svelte').default>();
	let loadError = $state('');
	let mounted = false;

	$effect(() => {
		if (!studio.hasDesktop || !(onScreen || studio.agentPrompt)) return;
		if (!Terminal) void load();
	});

	async function load() {
		try {
			Terminal = (await import('./AgentTerminal.svelte')).default;
		} catch (err) {
			loadError = errorMessage(err);
		}
	}

	// Nothing runs for a pane the user did not open now: one on screen when SliderCAD starts, or one that a
	// wider window gives a place of its own, out from behind another's tab.
	let widthBefore = workspaceLayout.width;
	$effect(() => {
		const resized = workspaceLayout.width !== widthBefore;
		widthBefore = workspaceLayout.width;
		if (!onScreen) return;
		agentSession.unseen = false;
		if (mounted && !resized) agentSession.open();
	});
	onMount(() => {
		mounted = true;
	});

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
				<div class="agent-toolbar__requests">
					<ToolbarButton
						label="Edit Model…"
						title={studio.activeLibraryReadOnly ? 'Read-only library' : 'Ask for a change'}
						disabled={!model || studio.activeLibraryReadOnly}
						onclick={() => studio.askToEditModel()}
					/>
					<ToolbarButton
						label="New Model…"
						title={agentSession.library?.read_only ? 'Read-only library' : 'Ask for a new model'}
						disabled={!agentSession.library || agentSession.library.read_only}
						onclick={() => agentSession.library && studio.askForNewModel(agentSession.library.id)}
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
	<AgentSkillNotice />
	{#if agentSession.request && session?.running && !agentSession.sending}
		<div class="nav-pane__notice">
			<Alert variant="info" onDismiss={() => (agentSession.request = null)}>
				{#snippet action()}
					<ToolbarButton label="Send" tone="primary" onclick={() => void agentSession.sendRequest()} />
				{/snippet}
				Send your request once {session.agent_label} is ready for it.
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
	<div class="agent-terminal" class:agent-terminal--idle={!session || agentSession.choosing}>
		{#if Terminal}
			<Terminal />
		{/if}
		{#if !session || agentSession.choosing}
			<AgentStart />
		{/if}
	</div>
</Pane>
