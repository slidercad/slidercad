<script lang="ts">
	import { errorMessage } from '../lib/errors';
	import { moveTarget, movablePaths, noticeMessage, unlockWarning } from '../lib/readOnlyNotices';
	import { studio } from '../lib/studioState.svelte';
	import type { ReadOnlyLibraryChange } from '../lib/types';
	import Alert from './Alert.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/**
	 * Says that files appeared in a read-only library, which SliderCAD replaces when it
	 * updates it, and offers to move new models to the user's own library, to leave
	 * them, or to unlock the library. Shown once per library per session.
	 */
	interface Props {
		notice: ReadOnlyLibraryChange;
	}

	let { notice }: Props = $props();

	/** Unlocking asks first: the next update will overwrite what is in the library. */
	let confirmingUnlock = $state(false);
	let busy = $state(false);
	let error = $state('');
	/** Set once the move is done; the notice then says so until it is dismissed. */
	let moved = $state('');

	let target = $derived(moveTarget(studio.config.libraries ?? []));
	let canMove = $derived(target !== null && movablePaths(notice).length > 0);

	function leave(): void {
		studio.dismissReadOnlyNotice(notice.library_id);
	}

	async function run(action: () => Promise<void>): Promise<void> {
		error = '';
		busy = true;
		try {
			await action();
		} catch (err) {
			error = errorMessage(err);
		} finally {
			busy = false;
		}
	}

	function move(): Promise<void> {
		return run(async () => {
			const resp = await studio.moveReadOnlyFiles(notice);
			const models = resp.files.filter((f) => f.endsWith('.py')).length;
			moved = `Moved ${models === 1 ? '1 model' : `${models} models`} to ${target?.name ?? 'your library'}.`;
		});
	}

	function unlock(): Promise<void> {
		return run(() => studio.unlockLibrary(notice.library_id));
	}
</script>

{#if moved}
	<Alert variant="success" compact onDismiss={leave}>{moved}</Alert>
{:else}
	<Alert variant="warning" title="{notice.library_name} changed" onDismiss={busy ? undefined : leave}>
		<!-- Laid out like a row's notice: the text, with its buttons at the bottom right. -->
		<div class="flex flex-wrap items-end justify-end gap-x-2 gap-y-1">
			<p class="min-w-0 grow break-words">
				{confirmingUnlock ? unlockWarning(notice.library_name) : noticeMessage(notice, target)}
			</p>
			<div class="flex shrink-0 items-center gap-1">
				{#if confirmingUnlock}
					<ToolbarButton label="Cancel" quiet disabled={busy} onclick={() => (confirmingUnlock = false)} />
					<ToolbarButton label="Unlock" tone="warning" disabled={busy} onclick={() => void unlock()} />
				{:else}
					<ToolbarButton label="Leave it" quiet disabled={busy} onclick={leave} />
					<ToolbarButton label="Unlock library" disabled={busy} onclick={() => (confirmingUnlock = true)} />
					{#if canMove}
						<ToolbarButton
							label={busy ? 'Moving…' : 'Move'}
							tone="warning"
							disabled={busy}
							onclick={() => void move()}
						/>
					{/if}
				{/if}
			</div>
		</div>
	</Alert>
{/if}
{#if error}
	<Alert variant="error" compact onDismiss={() => (error = '')}>{error}</Alert>
{/if}
