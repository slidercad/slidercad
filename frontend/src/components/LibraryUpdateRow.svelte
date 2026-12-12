<script lang="ts">
	import { untrack } from 'svelte';
	import * as api from '../lib/api';
	import { ApiRequestError } from '../lib/api';
	import { libraryRowAction } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import RowNotice from './RowNotice.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * The line under a Manage Libraries row when its files can be replaced: an
	 * update, or restoring what SliderCAD installed. The warning sits beside the
	 * one button that acts on it, the same for every library, so a single click
	 * is the user's informed yes. Why the row offers it is the badge's hover text.
	 */
	interface Props {
		libraryId: string;
		/** Set by the dialog while it or a check is busy, so only one change runs at a time. */
		disabled?: boolean;
		/** Reports whether this row is changing files, so the dialog can refuse to close mid-swap. */
		onbusychange?: (busy: boolean) => void;
	}

	let { libraryId, disabled = false, onbusychange }: Props = $props();

	let busy = $state(false);
	let error = $state('');
	let notice = $state('');

	$effect(() => {
		const working = busy;
		// The callback reads the dialog's state; keep that out of this effect's dependencies.
		untrack(() => onbusychange?.(working));
		return () => untrack(() => onbusychange?.(false));
	});

	let status = $derived(studio.libraryStatuses[libraryId]);
	let rowAction = $derived(libraryRowAction(status));

	const CHANGES_TITLE = 'See what changed on GitHub';
	const DISCARD_WARNING = 'Files you changed or added are discarded, so copy anything you want to keep first.';

	function message(err: unknown): string {
		return err instanceof Error ? err.message : String(err);
	}

	/**
	 * Installs exactly the commit the row shows: the latest one, or with
	 * `restore` the one already installed. A library SliderCAD did not download
	 * may already be that version; then SliderCAD only records where it came
	 * from and nothing is replaced.
	 */
	async function apply(commit: string, restore = false): Promise<void> {
		error = '';
		notice = '';
		busy = true;
		try {
			if (!restore && status?.adoptable) {
				try {
					await studio.adoptLibrary(libraryId, commit);
					notice = 'Library is up to date.';
					return;
				} catch (err) {
					if (!(err instanceof ApiRequestError && err.code === 'library_modified')) throw err;
				}
			}
			// The warning beside the button is the user's consent to replace edited
			// files, and to replace a library that is not read-only.
			const resp = await studio.updateLibrary(libraryId, { commit, discard_modified: true, force: true });
			if (!resp.ok || resp.cancelled) {
				error = resp.error || 'The library was not changed.';
				return;
			}
			// A backup is made only when the user's own dot-folder clashed with upstream's.
			if (resp.backup_path) {
				notice = `${restore ? 'Restored' : 'Updated'}. Your previous files are kept in ${resp.backup_path}.`;
			}
		} catch (err) {
			error = message(err);
		} finally {
			busy = false;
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
</script>

{#if rowAction === 'update' && status?.latest_commit}
	{@const latest = status.latest_commit}
	{@const compareUrl = status.compare_url}
	{#if studio.hasDesktop}
		<RowNotice tone="warning">
			Updating replaces this library with the latest version from GitHub. {DISCARD_WARNING}
			{#snippet actions()}
				{#if compareUrl}
					<ToolbarButton
						label="Changes"
						title={CHANGES_TITLE}
						external
						onclick={() => void viewChanges(compareUrl)}
					/>
				{/if}
				<ToolbarButton
					label={busy ? 'Updating…' : 'Update'}
					tone="primary"
					disabled={disabled || busy}
					data-library-action
					onclick={() => void apply(latest)}
				/>
			{/snippet}
		</RowNotice>
	{:else if compareUrl}
		<!-- Without the desktop app only the link to the changes is useful. -->
		<RowNotice>
			A newer version is on GitHub.
			{#snippet actions()}
				<ToolbarButton label="Changes" title={CHANGES_TITLE} href={compareUrl} />
			{/snippet}
		</RowNotice>
	{/if}
{:else if rowAction === 'restore' && status?.origin && studio.hasDesktop}
	{@const installed = status.origin.commit}
	<RowNotice tone="warning">
		Restoring puts back the version SliderCAD installed. {DISCARD_WARNING}
		{#snippet actions()}
			<ToolbarButton
				label={busy ? 'Restoring…' : 'Restore'}
				disabled={disabled || busy}
				data-library-action
				onclick={() => void apply(installed, true)}
			/>
		{/snippet}
	</RowNotice>
{/if}
{#if error}
	<Alert variant="error" compact>{error}</Alert>
{/if}
{#if notice}
	<Alert variant="success" compact onDismiss={() => (notice = '')}>{notice}</Alert>
{/if}
