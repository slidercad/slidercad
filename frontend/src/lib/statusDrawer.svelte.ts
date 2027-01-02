import { untrack } from 'svelte';
import type { BuildTimings } from './buildTimings';
import { studio } from './studioState.svelte';

type Drawer = 'error' | 'warning' | 'build';

/** What the build details say of a build. */
interface BuildSummary {
	title: string;
	/** Once it is done. */
	timings?: BuildTimings;
	output?: string;
	/** In place of output, for a build that has nothing else to show. */
	hint?: string;
}

/**
 * The details of the open model's last build, or of its failure or warning: the status bar has their buttons, the 3D
 * view shows them. They share one place there, so opening one closes the others.
 */
class StatusDrawerState {
	private shown = $state<Drawer | null>(null);
	/** Whether what the model printed is unfolded. It stays so from one build to the next, until the details close. */
	outputOpen = $state(false);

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

	/** What the model printed before it failed. Gone once its values change or the next build starts. */
	errorOutput = $derived(
		studio.rendering || studio.isOutdated(studio.modelFailure?.buildKey) ? undefined : studio.modelFailure?.output,
	);

	/**
	 * The build under way, or else the last one, whose output goes once its values change. Null without a build, and
	 * for a cancelled one that has nothing else to show then.
	 */
	build = $derived.by<BuildSummary | null>(() => {
		const { status } = studio;
		if (studio.rendering) return { title: 'Building', output: studio.liveOutput, hint: 'Nothing printed yet' };
		if (status.kind !== 'ok' && status.kind !== 'cancelled') return null;
		const output = studio.isOutdated(status.buildKey) ? undefined : status.output;
		if (status.kind === 'ok') return { title: 'Last build', output, timings: status.timings };
		return output === undefined ? null : { title: 'Build cancelled', output, hint: 'Nothing printed' };
	});

	private setOpen(drawer: Drawer, open: boolean): void {
		if (open) {
			this.shown = drawer;
			return;
		}
		// Untracked, for an effect that closes one not to run again whenever another opens.
		if (untrack(() => this.shown) !== drawer) return;
		this.shown = null;
		this.outputOpen = false;
	}
}

export const statusDrawer = new StatusDrawerState();
