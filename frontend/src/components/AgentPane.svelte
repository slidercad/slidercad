<script lang="ts">
	import { untrack } from 'svelte';
	import { agentSession, endedWell } from '../lib/agentSession.svelte';
	import { errorMessage } from '../lib/errors';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucidePower from '~icons/lucide/power';
	import AgentSkillNotice from './AgentSkillNotice.svelte';
	import AgentStart from './AgentStart.svelte';
	import AgentToolbar from './AgentToolbar.svelte';
	import Alert from './Alert.svelte';
	import IconButton from './IconButton.svelte';
	import Pane from './Pane.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The user's own AI agent, in a terminal. It starts when the user opens the pane, not when that is on
	 * screen as SliderCAD starts or comes into view by itself, and then runs until they stop it or quit. Only
	 * the desktop app has this pane.
	 */

	let onScreen = $derived(workspaceLayout.isOpen('agent'));
	let session = $derived(agentSession.session);
	let ended = $derived(session !== null && !session.running && !agentSession.starting);
	let failed = $derived(ended && session !== null && !endedWell(session));

	/** Nothing in the terminal to see, so what starts a session is in its place. */
	let idle = $derived(!session || (ended && !failed));

	/** The terminal loads when the pane is first shown or a request is written, which names the agent. It stays. */
	let Terminal = $state.raw<typeof import('./AgentTerminal.svelte').default>();
	let loadError = $state('');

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

	$effect(() => {
		if (onScreen) agentSession.unseen = false;
	});
	$effect(() => {
		if (workspaceLayout.opened?.pane === 'agent') untrack(() => agentSession.open());
	});
</script>

{#snippet restartButtons()}
	<div class="agent-start__buttons">
		{#if session?.can_continue}
			<ToolbarButton
				label="Resume Last Session"
				tone="primary"
				onclick={() => void agentSession.start(session.agent_id, { resume: true })}
			/>
		{/if}
		{#if session}
			<ToolbarButton
				label="New Session"
				tone={session.can_continue ? 'neutral' : 'primary'}
				onclick={() => void agentSession.start(session.agent_id)}
			/>
		{/if}
	</div>
{/snippet}

<Pane pane="agent" id="agent-pane">
	{#snippet actions()}
		{#if session?.running}
			<IconButton label="End session" icon={LucidePower} onclick={() => agentSession.stop()} />
		{/if}
	{/snippet}
	{#snippet toolbar()}
		{#if session || agentSession.starting}
			<AgentToolbar />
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
	{#if session && failed}
		<div class="nav-pane__notice">
			<Alert variant="warning" title="{session.agent_label} ended with an error (code {session.exit_code}).">
				{@render restartButtons()}
			</Alert>
		</div>
	{/if}
	<div class="agent-terminal" class:agent-terminal--idle={idle} class:agent-terminal--failed={failed}>
		{#if Terminal}
			<Terminal />
		{/if}
		{#if !session}
			<AgentStart />
		{:else if idle}
			<div class="agent-start">
				<p role="status">{session.agent_label} has ended.</p>
				{@render restartButtons()}
			</div>
		{/if}
	</div>
</Pane>
