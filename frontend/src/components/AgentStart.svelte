<script lang="ts">
	import { agentDetails } from '../lib/agentMeta';
	import { agentSession } from '../lib/agentSession.svelte';
	import { AGENT_GUIDE_URL } from '../lib/agentSkills';
	import LucideBot from '~icons/lucide/bot';
	import DocLink from './DocLink.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/** Starts the first session of the AI Agent pane, with the agent and library picked above it, or says what is missing. */

	let agent = $derived(agentSession.offered);
</script>

<div class="terminal-start">
	{#if agentSession.looking || agentSession.starting}
		<div class="flex items-center gap-2" role="status">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>{agentSession.starting ? 'Starting…' : 'Looking for AI agents…'}</span>
		</div>
	{:else if !agent}
		<p>
			No AI agent found. This pane runs one you have installed, such as Claude Code, Codex or Gemini CLI, with
			your own account.
		</p>
		<p class="hint">The <DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers installing one.</p>
		<ToolbarButton label="Look for Agents" quiet onclick={() => agentSession.lookAgain()} />
	{:else if !agentSession.library}
		<p>Add a library first. The agent works in its folder.</p>
	{:else}
		<ToolbarButton
			icon={LucideBot}
			label="Start {agent.label}"
			tone="primary"
			title={agentDetails(agent) || undefined}
			onclick={() => void agentSession.start(agent.id)}
		/>
		<p class="hint">
			It can read and change files and run commands, with your account and as it asks you. The
			<DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers what helps it make models.
		</p>
	{/if}
</div>
