<script lang="ts">
	import * as api from '../lib/api';
	import { ApiRequestError } from '../lib/api';
	import { libraryUpdateState, librarySourceLine, shortCommit } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';

	interface Props {
		libraryId: string;
		/** The library's saved read-only setting (not an unsaved draft change). */
		readOnly: boolean;
	}

	let { libraryId, readOnly }: Props = $props();

	type Confirm = { commit: string; reason: 'edited' | 'unlocked' | 'differs' };

	let busy = $state<'' | 'checking' | 'adopting' | 'updating'>('');
	let confirm = $state<Confirm | null>(null);
	let error = $state('');
	let notice = $state('');

	let status = $derived(studio.libraryStatuses[libraryId]);
	let rowState = $derived(libraryUpdateState(status));
	let sourceLine = $derived(librarySourceLine(status));

	function message(err: unknown): string {
		return err instanceof Error ? err.message : String(err);
	}

	function errorCode(err: unknown): string {
		return err instanceof ApiRequestError ? (err.code ?? '') : '';
	}

	function finished(backupPath: string | undefined): void {
		notice = backupPath ? `Updated. Your previous files are kept in ${backupPath}.` : '';
	}

	/** Updates to the commit the user saw. Asks first when local files would be replaced. */
	async function update(commit: string, confirmed = false): Promise<void> {
		error = '';
		notice = '';
		if (!confirmed && (status?.locally_modified || !readOnly)) {
			confirm = { commit, reason: status?.locally_modified ? 'edited' : 'unlocked' };
			return;
		}
		confirm = null;
		busy = 'updating';
		try {
			const resp = await studio.updateLibrary(libraryId, {
				commit,
				backup_modified: confirmed,
				force: confirmed && !readOnly,
			});
			finished(resp.backup_path);
		} catch (err) {
			const code = errorCode(err);
			if (code === 'library_modified' || code === 'library_writable') {
				confirm = { commit, reason: code === 'library_writable' ? 'unlocked' : 'edited' };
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
					confirm = { commit, reason: 'differs' };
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

	const CONFIRM_TEXT: Record<Confirm['reason'], string> = {
		edited: 'Files in this library were changed after SliderCAD installed it.',
		unlocked: 'This library is not read-only, so it may hold your own work.',
		differs:
			'This folder does not match the latest version on GitHub, so SliderCAD cannot tell your changes from upstream ones.',
	};
</script>

{#if rowState !== 'none'}
	<div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px]">
		{#if sourceLine}
			<span class="truncate font-mono opacity-70" title={status?.source}>{sourceLine}</span>
		{/if}
		{#if rowState === 'git'}
			<span class="badge badge-ghost badge-xs" title="A git checkout: update it with git, not SliderCAD">
				Git repo
			</span>
		{:else if rowState === 'update-available' && status?.latest_commit}
			{@const latest = status.latest_commit}
			<span class="badge badge-xs badge-info">Update available</span>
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
		{:else if rowState === 'up-to-date'}
			<span class="opacity-60">Up to date</span>
		{:else if rowState === 'not-checked'}
			<span class="opacity-60">Not checked yet</span>
		{:else if rowState === 'untracked'}
			<span class="opacity-60" title="SliderCAD does not know which version this folder holds">Not tracked</span>
			{#if studio.hasDesktop}
				<button type="button" class="btn btn-ghost btn-xs" disabled={busy !== ''} onclick={() => void adopt()}>
					{busy === 'checking' || busy === 'adopting' ? 'Checking…' : 'Check for updates'}
				</button>
			{/if}
		{/if}
		{#if status?.locally_modified}
			<span class="badge badge-xs badge-warning" title="Files differ from the version SliderCAD installed">
				Edited
			</span>
		{/if}
	</div>

	{#if confirm}
		{@const pending = confirm}
		<Alert variant="warning" compact>
			{CONFIRM_TEXT[pending.reason]} Updating replaces its files with the version from GitHub ({shortCommit(
				pending.commit,
			)}). SliderCAD keeps your current files in its library backups.
			{#snippet action()}
				<div class="flex gap-1">
					<button type="button" class="btn btn-ghost btn-xs" onclick={() => (confirm = null)}>Cancel</button>
					<button
						type="button"
						class="btn btn-warning btn-xs"
						disabled={busy !== ''}
						onclick={() => void update(pending.commit, true)}
					>
						Back up my changes and update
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
{/if}
