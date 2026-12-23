<script lang="ts">
	import { agentSession } from '../lib/agentSession.svelte';
	import { studio } from '../lib/studioState.svelte';
	import LucideBot from '~icons/lucide/bot';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideEllipsis from '~icons/lucide/ellipsis';
	import LucideHistory from '~icons/lucide/history';
	import LucideLayers from '~icons/lucide/layers';
	import MenuItem from './MenuItem.svelte';

	/**
	 * The name of the agent in the pane and its library, which open a menu to start one in their place: another
	 * agent the user has run, or the same one in another library they can edit.
	 */

	let session = $derived(agentSession.session);

	/** The menu is open while something in it has the focus. */
	function pick(action: () => void) {
		if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
		action();
	}

	/** Picking what already runs changes nothing. The New Session button is there to start over. */
	function change(agentId: string, libraryId: string) {
		const same = agentId === session?.agent_id && libraryId === session.library_id;
		if (!same || !session.running) void agentSession.start(agentId, { libraryId });
	}
</script>

{#if session}
	<div class="dropdown min-w-0 flex-1">
		<!-- Not a <button>: WebKit does not focus one on a click, so the menu would not open. -->
		<div
			tabindex="0"
			role="button"
			class="agent-menu__trigger"
			title={session.folder}
			aria-label="{session.agent_label} in {session.library_name}: change agent or library"
		>
			<span class="agent-menu__agent">{session.agent_label}</span>
			<span class="hint min-w-0 truncate">{session.library_name}</span>
			<LucideChevronDown class="agent-menu__chevron" aria-hidden="true" />
		</div>
		<ul class="menu-list dropdown-content w-56">
			{#each agentSession.recent as agent (agent.id)}
				<li>
					<MenuItem
						icon={LucideBot}
						label={agent.label}
						title="New session"
						selected={agent.id === session.agent_id}
						onclick={() => pick(() => change(agent.id, session.library_id))}
					/>
				</li>
			{/each}
			<li>
				<MenuItem
					icon={LucideEllipsis}
					label="Other Agents…"
					onclick={() => pick(() => (agentSession.choosing = true))}
				/>
			</li>
			<li class="my-1 border-t border-base-300" role="separator"></li>
			<!-- They scroll once there are many, and the entry below stays in reach. -->
			<li class="max-h-64 overflow-y-auto">
				<ul class="flex flex-col gap-(--menu-list-gap)">
					{#each studio.writableLibraries as library (library.id)}
						<li>
							<MenuItem
								icon={LucideLayers}
								label={library.name || library.id}
								title="New session"
								selected={library.id === session.library_id}
								onclick={() => pick(() => change(session.agent_id, library.id))}
							/>
						</li>
					{/each}
				</ul>
			</li>
			{#if session.can_continue}
				<li class="my-1 border-t border-base-300" role="separator"></li>
				<li>
					<MenuItem
						icon={LucideHistory}
						label="Continue Last Session"
						onclick={() => pick(() => agentSession.start(session.agent_id, { resume: true }))}
					/>
				</li>
			{/if}
		</ul>
	</div>
{/if}
