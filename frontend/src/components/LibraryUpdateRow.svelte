<script lang="ts">
	import * as api from '../lib/api';
	import { ApiRequestError } from '../lib/api';
	import { libraryRowAction, shortCommit } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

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

	/**
	 * Installs exactly the commit the user saw: a newer one, or with `restore` the
	 * one already installed, putting back files that were edited or deleted. Asks
	 * first whenever local files would be replaced; `confirmed` is the user's yes.
	 */
	async function update(commit: string, restore = false, confirmed = false): Promise<void> {
		error = '';
		notice = '';
		if (!confirmed && (restore || status?.locally_modified || !readOnly)) {
			confirm = { commit, reason: !readOnly && !status?.locally_modified ? 'unlocked' : 'edited', restore };
			return;
		}
		confirm = null;
		busy = 'updating';
		try {
			const resp = await studio.updateLibrary(libraryId, {
				commit,
				discard_modified: confirmed,
				force: confirmed && !readOnly,
			});
			// A backup is made only when the user's own dot-folder clashed with upstream's.
			if (resp.backup_path) {
				notice = `${restore ? 'Restored' : 'Updated'}. Your previous files are kept in ${resp.backup_path}.`;
			}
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
		if (!studio.hasDesktop) {
			window.open(url, '_blank', 'noopener,noreferrer');
			return;
		}
		try {
			await api.openExternalUrl(url);
		} catch (err) {
			error = message(err);
		}
	}

	/** Why the user is being asked, by reason. */
	const CONFIRM_REASON: Record<Confirm['reason'], string> = {
		edited: 'Files in this library were changed after SliderCAD installed it.',
		unlocked: 'This library is not read-only, so it may hold your own work.',
		differs:
			'This folder does not match the latest version on GitHub, so SliderCAD cannot tell your changes from upstream ones.',
	};

	/** The confirming button's label: what will happen to the library. */
	function confirmVerb(c: Confirm): string {
		if (c.restore) return 'Restore';
		return c.reason === 'differs' ? 'Replace' : 'Update';
	}

	function confirmTitle(c: Confirm): string {
		const version = shortCommit(c.commit);
		if (c.restore) return `Restore the installed version (${version})?`;
		return c.reason === 'differs' ? `Replace this folder with ${version}?` : `Update to ${version}?`;
	}

	function confirmText(c: Confirm): string {
		const what = c.restore
			? 'Restoring puts the library back exactly as SliderCAD installed it: edited files are reverted and deleted files return.'
			: `Updating replaces it with the version from GitHub.`;
		return `${CONFIRM_REASON[c.reason]} ${what} Files you changed or added are discarded, so copy anything you want to keep first.`;
	}
</script>

{#if rowAction}
	<div class="flex flex-wrap items-center gap-x-2 gap-y-1">
		{#if rowAction === 'update' && status?.latest_commit}
			{@const latest = status.latest_commit}
			{#if studio.hasDesktop}
				<ToolbarButton
					label={busy === 'updating' ? 'Updating…' : `Update to ${shortCommit(latest)}`}
					disabled={busy !== ''}
					onclick={() => void update(latest)}
				/>
			{/if}
			{#if status.compare_url}
				{@const compareUrl = status.compare_url}
				<ToolbarButton label="View changes" onclick={() => void viewChanges(compareUrl)} />
			{/if}
		{:else if rowAction === 'restore' && status?.origin && studio.hasDesktop}
			{@const installed = status.origin.commit}
			<ToolbarButton
				label={busy === 'updating' ? 'Restoring…' : `Restore ${shortCommit(installed)}`}
				title="Put back the files SliderCAD installed"
				disabled={busy !== ''}
				onclick={() => void update(installed, true)}
			/>
		{:else if rowAction === 'track'}
			<span class="hint" title="SliderCAD does not know which version this folder holds">
				Updates not tracked
			</span>
			<ToolbarButton
				label={busy === 'checking' || busy === 'adopting' ? 'Checking…' : 'Check for updates'}
				disabled={busy !== ''}
				onclick={() => void adopt()}
			/>
		{/if}
	</div>
{/if}

{#if confirm}
	{@const pending = confirm}
	<Alert variant="warning" title={confirmTitle(pending)} onDismiss={() => (confirm = null)}>
		<p>{confirmText(pending)}</p>
		<ToolbarButton
			label={confirmVerb(pending)}
			tone="warning"
			disabled={busy !== ''}
			onclick={() => void update(pending.commit, pending.restore, true)}
		/>
	</Alert>
{/if}
{#if error}
	<Alert variant="error" compact>{error}</Alert>
{/if}
{#if notice}
	<Alert variant="success" compact onDismiss={() => (notice = '')}>{notice}</Alert>
{/if}
