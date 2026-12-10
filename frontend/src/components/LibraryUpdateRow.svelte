<script lang="ts">
	import * as api from '../lib/api';
	import { ApiRequestError } from '../lib/api';
	import { libraryRowAction, shortCommit } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';

	interface Props {
		libraryId: string;
		/** The library's saved read-only setting (not an unsaved draft change). */
		readOnly: boolean;
	}

	let { libraryId, readOnly }: Props = $props();

	/**
	 * A pending replacement of the library's files, awaiting the user's yes.
	 * `restore` puts back the installed commit; otherwise it installs a newer one.
	 */
	type Confirm = { commit: string; reason: 'edited' | 'unlocked' | 'differs'; restore: boolean };

	let busy = $state<'' | 'checking' | 'adopting' | 'updating'>('');
	let confirm = $state<Confirm | null>(null);
	let error = $state('');
	let notice = $state('');

	let status = $derived(studio.libraryStatuses[libraryId]);
	// Where the library comes from is the icon beside its padlock and its state is
	// the badges beside its count; this line holds only what can be done about it.
	let rowAction = $derived.by(() => {
		const a = libraryRowAction(status);
		return a === 'track' && !studio.hasDesktop ? null : a;
	});

	function message(err: unknown): string {
		return err instanceof Error ? err.message : String(err);
	}

	function errorCode(err: unknown): string {
		return err instanceof ApiRequestError ? (err.code ?? '') : '';
	}

	function finished(backupPath: string | undefined, restored: boolean): void {
		const done = restored ? 'Restored' : 'Updated';
		notice = backupPath ? `${done}. Your previous files are kept in ${backupPath}.` : '';
	}

	/**
	 * What to do with the library's current files when they would be replaced:
	 * `ask` first, or once the user has answered, `backup` or `discard` them.
	 */
	type LocalFiles = 'ask' | 'backup' | 'discard';

	/**
	 * Installs exactly the commit the user saw: a newer one, or with `restore` the
	 * one already installed, putting back files that were edited or deleted. Asks
	 * first whenever local files would be replaced.
	 */
	async function update(commit: string, localFiles: LocalFiles = 'ask', restore = false): Promise<void> {
		error = '';
		notice = '';
		if (localFiles === 'ask' && (restore || status?.locally_modified || !readOnly)) {
			confirm = { commit, reason: !readOnly && !status?.locally_modified ? 'unlocked' : 'edited', restore };
			return;
		}
		confirm = null;
		busy = 'updating';
		try {
			const resp = await studio.updateLibrary(libraryId, {
				commit,
				backup_modified: localFiles === 'backup',
				discard_modified: localFiles === 'discard',
				force: localFiles !== 'ask' && !readOnly,
			});
			finished(resp.backup_path, restore);
		} catch (err) {
			const code = errorCode(err);
			if (code === 'library_modified' || code === 'library_writable') {
				confirm = { commit, reason: code === 'library_writable' ? 'unlocked' : 'edited', restore };
			} else {
				error = message(err);
			}
		} finally {
			busy = '';
		}
	}

	/** Checks GitHub, then starts tracking the library if its files match the latest commit. */
	async function adopt(): Promise<void> {
		error = '';
		notice = '';
		busy = 'checking';
		try {
			await studio.refreshLibraryStatus(true);
			const commit = studio.libraryStatuses[libraryId]?.latest_commit;
			if (!commit) {
				error = `GitHub did not report a version of ${status?.source ?? 'this library'}.`;
				return;
			}
			busy = 'adopting';
			try {
				await studio.adoptLibrary(libraryId, commit);
			} catch (err) {
				if (errorCode(err) === 'library_modified') {
					confirm = { commit, reason: 'differs', restore: false };
				} else {
					throw err;
				}
			}
		} catch (err) {
			error = message(err);
		} finally {
			busy = '';
		}
	}

	async function viewChanges(url: string): Promise<void> {
		error = '';
		try {
			await api.openExternalUrl(url);
		} catch (err) {
			error = message(err);
		}
	}

	const CONFIRM_REASON: Record<Confirm['reason'], string> = {
		edited: 'Files in this library were changed after SliderCAD installed it.',
		unlocked: 'This library is not read-only, so it may hold your own work.',
		differs:
			'This folder does not match the latest version on GitHub, so SliderCAD cannot tell your changes from upstream ones.',
	};

	function confirmText(c: Confirm): string {
		const version = shortCommit(c.commit);
		const what = c.restore
			? `Restoring puts back the version SliderCAD installed (${version}), including any files that were deleted.`
			: `Updating replaces its files with the version from GitHub (${version}).`;
		return `${CONFIRM_REASON[c.reason]} ${what} Back up first to keep your current files in SliderCAD's library backups, or go ahead without a backup to discard them.`;
	}
</script>

{#if rowAction}
	<div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-2xs">
		{#if rowAction === 'update' && status?.latest_commit}
			{@const latest = status.latest_commit}
			{#if studio.hasDesktop}
				<button
					type="button"
					class="btn btn-primary btn-xs"
					disabled={busy !== ''}
					onclick={() => void update(latest)}
				>
					{busy === 'updating' ? 'Updating…' : `Update to ${shortCommit(latest)}`}
				</button>
			{/if}
			{#if status.compare_url}
				{#if studio.hasDesktop}
					<button
						type="button"
						class="btn btn-ghost btn-xs"
						onclick={() => void viewChanges(status.compare_url ?? '')}
					>
						View changes
					</button>
				{:else}
					<a class="btn btn-ghost btn-xs" href={status.compare_url} target="_blank" rel="noopener noreferrer">
						View changes
					</a>
				{/if}
			{/if}
		{:else if rowAction === 'restore' && status?.origin && studio.hasDesktop}
			{@const installed = status.origin.commit}
			<button
				type="button"
				class="btn btn-ghost btn-xs"
				title="Put back the files SliderCAD installed, backing up the current ones"
				disabled={busy !== ''}
				onclick={() => void update(installed, 'ask', true)}
			>
				{busy === 'updating' ? 'Restoring…' : `Restore ${shortCommit(installed)}`}
			</button>
		{:else if rowAction === 'track'}
			<span class="hint" title="SliderCAD does not know which version this folder holds">
				Updates not tracked
			</span>
			<button type="button" class="btn btn-ghost btn-xs" disabled={busy !== ''} onclick={() => void adopt()}>
				{busy === 'checking' || busy === 'adopting' ? 'Checking…' : 'Check for updates'}
			</button>
		{/if}
	</div>
{/if}

{#if confirm}
	{@const pending = confirm}
	<Alert variant="warning" compact>
		{confirmText(pending)}
		{#snippet action()}
			<div class="flex gap-1">
				<button type="button" class="btn btn-ghost btn-xs" onclick={() => (confirm = null)}>Cancel</button>
				<button
					type="button"
					class="btn btn-ghost btn-xs"
					disabled={busy !== ''}
					onclick={() => void update(pending.commit, 'discard', pending.restore)}
				>
					{pending.restore ? 'Restore without backup' : 'Update without backup'}
				</button>
				<button
					type="button"
					class="btn btn-warning btn-xs"
					disabled={busy !== ''}
					onclick={() => void update(pending.commit, 'backup', pending.restore)}
				>
					{pending.restore ? 'Back up and restore' : 'Back up and update'}
				</button>
			</div>
		{/snippet}
	</Alert>
{/if}
{#if error}
	<Alert variant="error" compact>{error}</Alert>
{/if}
{#if notice}
	<Alert variant="success" compact onDismiss={() => (notice = '')}>{notice}</Alert>
{/if}
