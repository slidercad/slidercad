<script lang="ts">
	import { agentDetails } from '../lib/agentMeta';
	import { agentSession } from '../lib/agentSession.svelte';
	import { studio } from '../lib/studioState.svelte';
	import LucideBot from '~icons/lucide/bot';
	import LucideHistory from '~icons/lucide/history';
	import LucideLayers from '~icons/lucide/layers';
	import LucidePlus from '~icons/lucide/plus';
	import LucideRefreshCw from '~icons/lucide/refresh-cw';
	import AgentPicker from './AgentPicker.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * The agent in the pane and the library it works in, each with a menu to start one in its place: another
	 * agent found on this computer, or the same one in another library they can edit. While one runs, the agent's menu
	 * also starts over or goes back to the last conversation. The pane itself offers both once it has ended.
	 */

	let session = $derived(agentSession.session);
	/** The one in use is there even if it is read-only. */
	let libraries = $derived(studio.config.libraries.filter((l) => !l.read_only || l.id === session?.library_id));

	/** Picking what already runs changes nothing. New Session is there to start over. */
	function change(agentId: string, libraryId: string) {
		const same = agentId === session?.agent_id && libraryId === session.library_id;
		if (!same || !session.running) void agentSession.start(agentId, { libraryId });
	}
</script>

{#if session}
	<div class="terminal-toolbar">
		<AgentPicker
			icon={LucideBot}
			label="Agent"
			value={session.agent_label}
			title={agentDetails({ version: session.agent_version, path: session.agent_path }, session.agent_label)}
		>
			{#each agentSession.byLastUse as agent (agent.id)}
				<li>
					<MenuItem
						icon={LucideBot}
						label={agent.label}
						title={agentDetails(agent, 'New session')}
						selected={agent.id === session.agent_id}
						onclick={() => change(agent.id, session.library_id)}
					/>
				</li>
			{/each}
			<li>
				<MenuItem
					icon={LucideRefreshCw}
					label={agentSession.looking ? 'Looking for Agents…' : 'Look for Agents'}
					disabled={agentSession.looking}
					onclick={() => agentSession.lookAgain()}
				/>
			</li>
			{#if session.running}
				<li class="my-1 border-t border-base-300" role="separator"></li>
				<li>
					<MenuItem
						icon={LucidePlus}
						label="New Session"
						onclick={() => agentSession.start(session.agent_id)}
					/>
				</li>
				{#if session.can_continue}
					<li>
						<MenuItem
							icon={LucideHistory}
							label="Resume Last Session"
							onclick={() => agentSession.start(session.agent_id, { resume: true })}
						/>
					</li>
				{/if}
			{/if}
		</AgentPicker>
		<AgentPicker icon={LucideLayers} label="Library" value={session.library_name} title={session.folder}>
			{#each libraries as library (library.id)}
				<li>
					<MenuItem
						icon={LucideLayers}
						label={library.name || library.id}
						title="New session"
						selected={library.id === session.library_id}
						onclick={() => change(session.agent_id, library.id)}
					/>
				</li>
			{/each}
		</AgentPicker>
	</div>
{/if}
