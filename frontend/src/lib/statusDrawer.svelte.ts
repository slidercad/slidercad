import { untrack } from 'svelte';
import { studio } from './studioState.svelte';

type Drawer = 'error' | 'warning' | 'build';

/**
 * The details of the open model's last build, or of its failure or warning: the status bar has their buttons, the 3D
 * view shows them. They share one place there, so opening one closes the others.
 */
class StatusDrawerState {
	private shown = $state<Drawer | null>(null);

	get errorOpen(): boolean {
		return this.shown === 'error';
	}
	set errorOpen(open: boolean) {
		this.setOpen('error', open);
	}

	get warningOpen(): boolean {
		return this.shown === 'warning';
	}
	set warningOpen(open: boolean) {
		this.setOpen('warning', open);
	}

	get buildOpen(): boolean {
		return this.shown === 'build';
	}
	set buildOpen(open: boolean) {
		this.setOpen('build', open);
	}

	/** What the last build warned of, if anything. */
	warning = $derived(studio.status.kind === 'ok' ? (studio.status.previewWarning ?? '') : '');
	warningTraceback = $derived(studio.status.kind === 'ok' ? studio.status.previewTraceback : undefined);

	private setOpen(drawer: Drawer, open: boolean): void {
		if (open) this.shown = drawer;
		// Untracked, for an effect that closes one not to run again whenever another opens.
		else if (untrack(() => this.shown) === drawer) this.shown = null;
	}
}

export const statusDrawer = new StatusDrawerState();
