<script lang="ts">
	import { agentDetails } from '../lib/agentMeta';
	import { agentSession } from '../lib/agentSession.svelte';
	import { AGENT_GUIDE_URL } from '../lib/agentSkills';
	import { studio } from '../lib/studioState.svelte';
	import LucideBot from '~icons/lucide/bot';
	import DocLink from './DocLink.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The agents found on this computer and the libraries they can work in, to pick one of each. The AI Agent
	 * pane has it until there is a session, which has its own menus for both.
	 */

	let library = $derived(agentSession.library);
	let libraries = $derived(studio.writableLibraries);
	let agents = $derived(agentSession.byLastUse);
</script>

{#snippet lookButton()}
	<ToolbarButton label="Look for Agents" quiet onclick={() => agentSession.lookAgain()} />
{/snippet}

<div class="terminal-start">
	{#if agentSession.looking || agentSession.starting}
		<div class="flex items-center gap-2" role="status">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>{agentSession.starting ? 'Starting…' : 'Looking for AI agents…'}</span>
		</div>
	{:else if agents.length === 0}
		<p>
			No AI agent found. This pane runs one you have installed, such as Claude Code, Codex or Gemini CLI, with
			your own account.
		</p>
		<p class="hint">The <DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers installing one.</p>
		{@render lookButton()}
	{:else if !library}
		<p>Add a library first. The agent works in its folder.</p>
	{:else}
		{#if libraries.length > 1}
			<label class="terminal-start__library">
				<span>Start your AI agent in</span>
				<select
					value={library.id}
					onchange={(e) => (agentSession.pickedLibraryId = e.currentTarget.value)}
					class="select-bordered select w-auto text-xs select-xs"
				>
					{#each libraries as each (each.id)}
						<option value={each.id}>{each.name || each.id}</option>
					{/each}
				</select>
			</label>
		{:else}
			<p>Start your AI agent in <strong>{library.name || library.id}</strong>.</p>
		{/if}
		<ul class="terminal-start__buttons">
			{#each agents as agent (agent.id)}
				<li>
					<ToolbarButton
						icon={LucideBot}
						label={agent.label}
						ariaLabel="Start {agent.label}"
						title={agentDetails(agent) || undefined}
						onclick={() => void agentSession.start(agent.id)}
					/>
				</li>
			{/each}
			<li>{@render lookButton()}</li>
		</ul>
		<p class="hint">
			It can read and change files and run commands, with your account and as it asks you. The
			<DocLink href={AGENT_GUIDE_URL}>setup guide</DocLink> covers what helps it make models.
		</p>
	{/if}
</div>
