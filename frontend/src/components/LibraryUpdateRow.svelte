<script lang="ts">
	import { untrack } from 'svelte';
	import * as api from '../lib/api';
	import { ApiRequestError } from '../lib/api';
	import { libraryRowAction } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	interface Props {
		libraryId: string;
		/** The library's saved read-only setting (not an unsaved draft change). */
		readOnly: boolean;
		/** Set by the dialog while it or a check is busy, so only one change runs at a time. */
		disabled?: boolean;
		/** Reports whether this row is changing files, so the dialog can refuse to close mid-swap. */
		onbusychange?: (busy: boolean) => void;
	}

	let { libraryId, readOnly, disabled = false, onbusychange }: Props = $props();

	/**
	 * A pending replacement of the library's files, awaiting the user's yes.
	 * `restore` puts back the installed commit; otherwise it installs the latest one.
	 */
	type Confirm = { commit: string; reason: 'edited' | 'unlocked' | 'differs'; restore: boolean };

	let busy = $state<'' | 'checking' | 'updating'>('');
	let confirm = $state<Confirm | null>(null);
	let error = $state('');
	let notice = $state('');

	$effect(() => {
		const working = busy !== '';
		// The callback reads the dialog's state; keep that out of this effect's dependencies.
		untrack(() => onbusychange?.(working));
		return () => untrack(() => onbusychange?.(false));
	});

	let status = $derived(studio.libraryStatuses[libraryId]);
	// Where the library comes from is the icon beside its padlock and its state is
	// the badges beside its count; this line holds only what can be done about it.
	let rowAction = $derived.by(() => {
		const a = libraryRowAction(status);
		if (studio.hasDesktop) return a;
		// Without the desktop app only the link to the changes is useful.
		return a === 'update' && status?.compare_url ? a : null;
	});

	// A pending confirmation is moot once the row has nothing left to offer.
	$effect(() => {
		if (!rowAction) confirm = null;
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
		if (!confirmed && status?.adoptable) {
			await updateUntracked(commit);
			return;
		}
		if (!confirmed && (restore || status?.locally_modified || !readOnly)) {
			confirm = { commit, reason: !readOnly && !status?.locally_modified ? 'unlocked' : 'edited', restore };
			return;
		}
		// The saved setting can lag the server's, so a confirmed "unlocked" warning forces too.
		const force = confirmed && (!readOnly || confirm?.reason === 'unlocked');
		confirm = null;
		busy = 'updating';
		try {
			const resp = await studio.updateLibrary(libraryId, { commit, discard_modified: confirmed, force });
			if (!resp.ok || resp.cancelled) {
				error = resp.error || 'The library was not changed.';
				return;
			}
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

	/**
	 * A library SliderCAD did not download: if its files already are the latest
	 * version, SliderCAD records that and there is nothing to install; otherwise
	 * updating replaces files it cannot vouch for, so it asks first.
	 */
	async function updateUntracked(commit: string): Promise<void> {
		busy = 'checking';
		try {
			await studio.adoptLibrary(libraryId, commit);
			notice = 'Already up to date.';
		} catch (err) {
			if (errorCode(err) === 'library_modified') {
				confirm = { commit, reason: 'differs', restore: false };
			} else {
				error = message(err);
			}
		} finally {
			busy = '';
		}
	}

	/** Asks GitHub for the latest version, which the row then offers as an update if this folder differs. */
	async function checkForUpdates(): Promise<void> {
		error = '';
		notice = '';
		busy = 'checking';
		try {
			await studio.checkLibraryUpdates();
			error = studio.libraryCheckError;
			if (!error && !studio.libraryStatuses[libraryId]?.adoptable) notice = 'Up to date.';
		} catch (err) {
			error = message(err);
		} finally {
			busy = '';
		}
	}

	/** Desktop only: a browser follows the link itself. */
	async function viewChanges(url: string): Promise<void> {
		error = '';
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
		differs: 'SliderCAD did not download this library, so it cannot tell whether you changed any of its files.',
	};

	/** The confirming button's label: what will happen to the library. */
	function confirmVerb(c: Confirm): string {
		return c.restore ? 'Restore' : 'Update';
	}

	function confirmTitle(c: Confirm): string {
		return c.restore ? 'Restore this library?' : 'Update this library?';
	}

	function confirmText(c: Confirm): string {
		const what = c.restore
			? 'Restoring puts the library back exactly as SliderCAD installed it: edited files are reverted and deleted files return.'
			: 'Updating replaces it with the latest version from GitHub.';
		return `${CONFIRM_REASON[c.reason]} ${what} Files you changed or added are discarded, so copy anything you want to keep first.`;
	}
</script>

{#if rowAction}
	<div class="flex flex-wrap items-center gap-x-2 gap-y-1">
		{#if rowAction === 'update' && status?.latest_commit}
			{@const latest = status.latest_commit}
			{#if studio.hasDesktop}
				<ToolbarButton
					label={busy === 'updating' ? 'Updating…' : busy === 'checking' ? 'Checking…' : 'Update'}
					tone="primary"
					disabled={disabled || busy !== ''}
					data-library-action
					onclick={() => void update(latest)}
				/>
			{/if}
			{#if status.compare_url}
				{@const compareUrl = status.compare_url}
				<ToolbarButton
					label="View changes"
					href={studio.hasDesktop ? undefined : compareUrl}
					onclick={studio.hasDesktop ? () => void viewChanges(compareUrl) : undefined}
				/>
			{/if}
		{:else if rowAction === 'restore' && status?.origin}
			{@const installed = status.origin.commit}
			<ToolbarButton
				label={busy === 'updating' ? 'Restoring…' : 'Restore'}
				title="Put back the files SliderCAD installed"
				disabled={disabled || busy !== ''}
				data-library-action
				onclick={() => void update(installed, true)}
			/>
		{:else if rowAction === 'check'}
			<ToolbarButton
				label={busy === 'checking' ? 'Checking…' : 'Check for updates'}
				disabled={disabled || busy !== ''}
				data-library-action
				onclick={() => void checkForUpdates()}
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
			disabled={disabled || busy !== ''}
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
