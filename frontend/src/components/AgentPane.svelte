<script lang="ts">
	import { agentDetails } from '../lib/agentMeta';
	import { agentSession } from '../lib/agentSession.svelte';
	import { studio } from '../lib/studioState.svelte';
	import { loadTerminal } from '../lib/terminalLoader.svelte';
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

	let session = $derived(agentSession.session);
	/** Which program it was, for when it fails: there may be several, or an old one. */
	let program = $derived(agentDetails({ version: session?.agent_version, path: session?.agent_path }));

	/** Also loaded for a request that is being written, as it names the agent. */
	const terminal = loadTerminal(
		agentSession,
		() => import('./AgentTerminal.svelte'),
		() => studio.agentPrompt !== null,
	);
</script>

{#snippet restartButtons()}
	<div class="terminal-start__buttons">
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
	{#if agentSession.error || terminal.error}
		<div class="nav-pane__notice">
			<Alert variant="error">{agentSession.error || terminal.error}</Alert>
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
	{#if session && agentSession.failed}
		<div class="nav-pane__notice">
			<Alert variant="warning" title="{session.agent_label} ended with an error (code {session.exit_code}).">
				{#if program}
					<p class="hint wrap-anywhere">{program}</p>
				{/if}
				{@render restartButtons()}
			</Alert>
		</div>
	{/if}
	<div
		class="pty-terminal"
		class:pty-terminal--idle={agentSession.idle}
		class:pty-terminal--failed={agentSession.failed}
	>
		{#if terminal.Terminal}
			<terminal.Terminal />
		{/if}
		{#if !session}
			<AgentStart />
		{:else if agentSession.idle}
			<div class="terminal-start">
				<p role="status">{session.agent_label} has ended.</p>
				{@render restartButtons()}
			</div>
		{/if}
	</div>
</Pane>
