<script lang="ts">
	import { agentSession } from '../lib/agentSession.svelte';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import LucideHistory from '~icons/lucide/history';
	import LucideSearch from '~icons/lucide/search';
	import MenuItem from './MenuItem.svelte';

	/** The name of the agent in the pane and its library, which open a menu to start another in its place. */

	let session = $derived(agentSession.session);

	/** The menu is open while something in it has the focus. */
	function pick(action: () => void) {
		if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
		action();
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
			aria-label="{session.agent_label} in {session.library_name}: change agent"
		>
			<span class="agent-menu__agent">{session.agent_label}</span>
			<span class="hint min-w-0 truncate">{session.library_name}</span>
			<LucideChevronDown class="agent-menu__chevron" aria-hidden="true" />
		</div>
		<ul class="menu-list dropdown-content w-52">
			{#each agentSession.agents as agent (agent.id)}
				<li>
					<MenuItem
						label={agent.label}
						title="New session"
						selected={agent.id === session.agent_id}
						onclick={() => pick(() => agentSession.start(agent.id))}
					/>
				</li>
			{/each}
			<li class="my-1 border-t border-base-300" role="separator"></li>
			{#if session.can_continue}
				<li>
					<MenuItem
						icon={LucideHistory}
						label="Continue Last Session"
						onclick={() => pick(() => agentSession.start(session.agent_id, { resume: true }))}
					/>
				</li>
			{/if}
			<li>
				<MenuItem
					icon={LucideSearch}
					label="Look for Agents"
					onclick={() => pick(() => agentSession.lookAgain())}
				/>
			</li>
		</ul>
	</div>
{/if}
