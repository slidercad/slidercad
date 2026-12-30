import { untrack } from 'svelte';
import { errorMessage } from './errors';
import type { StreamName } from './terminalStream';
import { studio } from './studioState.svelte';
import { workspaceLayout } from './workspaceLayout.svelte';

/** The parts of a session that depend on whether its pane is on screen. */
interface OpenedSession {
	readonly pane: StreamName;
	unseen: boolean;
	open(): void;
}

/**
 * Loads the terminal of a pane when that is first shown or `needed`, as xterm is large, and tells the session
 * when the user opens the pane. The terminal stays from then on. Call it as the pane's component is set up.
 */
export function loadTerminal<Terminal>(
	session: OpenedSession,
	load: () => Promise<{ default: Terminal }>,
	needed: () => boolean = () => false,
) {
	let Terminal = $state.raw<Terminal>();
	let error = $state('');
	const onScreen = $derived(workspaceLayout.isOnScreen(session.pane));
	const wanted = $derived(studio.hasDesktop && (onScreen || needed()));

	$effect(() => {
		if (!wanted || untrack(() => Terminal)) return;
		load().then(
			(module) => (Terminal = module.default),
			(err) => (error = errorMessage(err)),
		);
	});
	$effect(() => {
		if (onScreen) session.unseen = false;
	});
	// Not when the pane is on screen as SliderCAD starts, or comes into view by itself.
	$effect(() => {
		if (workspaceLayout.opened?.pane === session.pane) untrack(() => session.open());
	});

	return {
		get Terminal() {
			return Terminal;
		},
		get error() {
			return error;
		},
	};
}
