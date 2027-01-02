<script lang="ts">
	import { agentDetails } from '../lib/agentMeta';
	import { agentSession } from '../lib/agentSession.svelte';
	import { studio } from '../lib/studioState.svelte';
	import LucideBot from '~icons/lucide/bot';
	import LucideHistory from '~icons/lucide/history';
	import LucideMessageSquare from '~icons/lucide/message-square';
	import LucidePlus from '~icons/lucide/plus';
	import LucideRefreshCw from '~icons/lucide/refresh-cw';
	import AgentPicker from './AgentPicker.svelte';
	import LibraryPicker from './LibraryPicker.svelte';
	import MenuItem from './MenuItem.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The agent in the pane and the library it works in, each with a menu to start one in its place: another
	 * agent found on this computer, or the same one in another library they can edit. Before the first session
	 * the menus only choose what that starts with. While one runs, the agent's menu also starts over or goes
	 * back to the last conversation. The pane itself offers both once it has ended.
	 */

	let session = $derived(agentSession.session);
	let agent = $derived(
		session
			? {
					id: session.agent_id,
					label: session.agent_label,
					version: session.agent_version,
					path: session.agent_path,
				}
			: agentSession.offered,
	);
	let library = $derived(
		session ? { id: session.library_id, name: session.library_name, path: session.folder } : agentSession.library,
	);
	/** The one in use is there even if it is read-only. */
	let libraries = $derived(studio.config.libraries.filter((l) => !l.read_only || l.id === library?.id));
	let canAskNew = $derived(Boolean(library && !studio.readOnlyLibraryIds.has(library.id)));
	let canAsk = $derived(studio.activeModel !== null || canAskNew);
	let askTitle = $derived(
		studio.activeModel
			? `Ask ${agent?.label ?? 'AI agent'} about ${studio.activeModel.name}`
			: library
				? `Ask ${agent?.label ?? 'AI agent'} for a new model in ${library.name || library.id}`
				: undefined,
	);

	function handleAsk() {
		if (studio.activeModel) {
			studio.askAboutOpenModel();
		} else if (library && canAskNew) {
			studio.askForNewModel(library.id);
		}
	}

	function pickAgent(id: string) {
		if (session) change(id, session.library_id);
		else agentSession.pickedAgentId = id;
	}

	function pickLibrary(id: string) {
		if (session) change(session.agent_id, id);
		else agentSession.pickedLibraryId = id;
	}

	/** Picking what already runs changes nothing. New Session is there to start over. */
	function change(agentId: string, libraryId: string) {
		const same = agentId === session?.agent_id && libraryId === session.library_id;
		if (!same || !session.running) void agentSession.start(agentId, { libraryId });
	}
</script>

{#if agent}
	<div class="terminal-toolbar">
		<AgentPicker icon={LucideBot} label="Agent" value={agent.label} title={agentDetails(agent, agent.label)}>
			{#each agentSession.byLastUse as each (each.id)}
				<li>
					<MenuItem
						icon={LucideBot}
						label={each.label}
						title={agentDetails(each, session ? 'New session' : '') || undefined}
						selected={each.id === agent.id}
						onclick={() => pickAgent(each.id)}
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
			{#if session?.running}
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
		{#if library}
			<LibraryPicker
				{libraries}
				selected={library.id}
				value={library.name || library.id}
				title={library.path}
				itemTitle={session ? 'New session' : undefined}
				onPick={pickLibrary}
			/>
		{/if}
		<div class="terminal-toolbar__end">
			<ToolbarButton
				label="Ask"
				icon={LucideMessageSquare}
				title={askTitle}
				disabled={!canAsk}
				onclick={handleAsk}
			/>
		</div>
	</div>
{/if}
