<script lang="ts">
	import { agentSession } from '../lib/agentSession.svelte';
	import { AGENT_GUIDE_URL } from '../lib/agentSkills';
	import DocLink from './DocLink.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/** The AI Agent pane before its first session: the agents found on this computer, to pick one. */

	let library = $derived(agentSession.library);
</script>

{#snippet lookButton()}
	<ToolbarButton label="Look for Agents" onclick={() => agentSession.lookAgain()} />
{/snippet}

<div class="agent-start">
	{#if agentSession.looking || agentSession.starting}
		<div class="flex items-center gap-2">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>{agentSession.starting ? 'Starting…' : 'Looking for AI agents…'}</span>
		</div>
	{:else if agentSession.agents.length === 0}
		<p>
			No AI agent found. This pane runs one you have installed, such as Claude Code, Codex or Gemini CLI, with
			your own account.
		</p>
		<p class="hint">The <DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers installing one.</p>
		{@render lookButton()}
	{:else if !library}
		<p>Add a library first. The agent works in its folder.</p>
	{:else}
		<p>Start your AI agent in <strong>{library.name || library.id}</strong>.</p>
		<ul class="agent-start__agents">
			{#each agentSession.agents as agent (agent.id)}
				<li class="agent-start__agent">
					<span class="min-w-0 flex-1 truncate">{agent.label}</span>
					{#if agent.can_continue}
						<ToolbarButton
							label="Continue"
							title="Continue last session"
							ariaLabel="Continue last session of {agent.label}"
							onclick={() => void agentSession.start(agent.id, { resume: true })}
						/>
					{/if}
					<ToolbarButton
						label="Start"
						ariaLabel="Start {agent.label}"
						tone={agent === (agentSession.preferred ?? agentSession.agents[0]) ? 'primary' : 'neutral'}
						onclick={() => void agentSession.start(agent.id)}
					/>
				</li>
			{/each}
		</ul>
		{@render lookButton()}
		<p class="hint">
			It can read and change files and run commands, with your account and as it asks you. The
			<DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers what helps it make models.
		</p>
	{/if}
</div>
