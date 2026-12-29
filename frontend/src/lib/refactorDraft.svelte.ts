import { untrack } from 'svelte';
import { ApiRequestError, previewRefactor } from './api';
import { errorMessage } from './errors';
import { RequestSequence } from './requestSequence';
import { studio } from './studioState.svelte';
import type { RefactorPreview, RefactorRequest } from './types';

/** A rename or move, and the library that what it is about is in. */
export interface Proposal {
	libraryId: string;
	change: RefactorRequest;
}

/**
 * A rename or move while its dialog is open. It asks what `proposed` would do each time that changes, and
 * `preview` is only ever the answer about the change as it is now. Make one while a component sets up.
 */
export class RefactorDraft {
	preview = $state.raw<RefactorPreview | null>(null);
	loading = $state(false);
	applying = $state(false);
	error = $state('');
	canApply = $derived(Boolean(this.preview?.can_apply && this.preview.changed && !this.loading && !this.applying));
	/** Whether applying it changes files other than those that move. */
	updatesImports = $derived((this.preview?.rewrites.length ?? 0) > 0);

	private proposal: Proposal | null = null;
	private seq = new RequestSequence();

	/** `delayMs` waits for the user to stop typing. */
	constructor(proposed: () => Proposal | null, delayMs = 0) {
		$effect(() => {
			const proposal = proposed();
			return untrack(() => this.propose(proposal, delayMs));
		});
	}

	/** Returns what drops it again. */
	private propose(proposal: Proposal | null, delayMs: number): () => void {
		this.proposal = proposal;
		this.preview = null;
		this.error = '';
		this.loading = proposal !== null;
		const timer = proposal ? setTimeout(() => void this.read(), delayMs) : undefined;
		return () => {
			clearTimeout(timer);
			this.seq.begin();
		};
	}

	private async read(): Promise<void> {
		if (!this.proposal) return;
		const { libraryId, change } = this.proposal;
		const ticket = this.seq.begin();
		this.preview = null;
		this.loading = true;
		try {
			const preview = await previewRefactor(libraryId, change);
			if (this.seq.isLatest(ticket)) this.preview = preview;
		} catch (err) {
			if (this.seq.isLatest(ticket)) this.error = errorMessage(err);
		} finally {
			if (this.seq.isLatest(ticket)) this.loading = false;
		}
	}

	/** Does what the preview says. False when it could not; after a change on disk there is a new preview to confirm. */
	async apply(): Promise<boolean> {
		if (!this.proposal || !this.preview || !this.canApply) return false;
		const { libraryId, change } = this.proposal;
		this.applying = true;
		this.error = '';
		try {
			await studio.applyRefactor(libraryId, { ...change, fingerprint: this.preview.fingerprint });
			return true;
		} catch (err) {
			if (err instanceof ApiRequestError && err.status === 409) await this.read();
			// Why there is no new preview says more than that one was needed.
			this.error ||= errorMessage(err);
			return false;
		} finally {
			this.applying = false;
		}
	}
}
