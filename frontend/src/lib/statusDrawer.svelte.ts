import { studio } from './studioState.svelte';

/** The details of the open model's last build, or of its failure or warning: the status bar has their buttons, the 3D view shows them. */
class StatusDrawerState {
	errorOpen = $state(false);
	warningOpen = $state(false);
	buildOpen = $state(false);

	/** What the last build warned of, if anything. */
	warning = $derived(studio.status.kind === 'ok' ? (studio.status.previewWarning ?? '') : '');
	warningTraceback = $derived(studio.status.kind === 'ok' ? studio.status.previewTraceback : undefined);
}

export const statusDrawer = new StatusDrawerState();
