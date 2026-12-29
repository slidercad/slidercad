import { agentSession } from './agentSession.svelte';
import type { PaneId } from './layout';
import { terminalSession } from './terminalSession.svelte';

/** Whether a pane has something the user has not seen, which a dot on its icon and tab says. */
export function hasNotice(pane: PaneId): boolean {
	return [agentSession, terminalSession].some((session) => session.pane === pane && session.unseen);
}
