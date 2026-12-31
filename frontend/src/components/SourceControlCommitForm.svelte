<script lang="ts">
	import { sourceControl } from '../lib/sourceControlState.svelte';
	import { submitOnCtrlEnter } from '../lib/submitShortcut';
	import Alert from './Alert.svelte';

	/** Commits the files selected in the list around it, after saying what may be wrong with that. */

	let warnings = $derived(sourceControl.warnings);
	let count = $derived(sourceControl.selectedPaths.length);
	let committing = $derived(sourceControl.busyAction === 'commit');
	let canCommit = $derived(
		sourceControl.busyAction === null && count > 0 && sourceControl.commitMessage.trim() !== '',
	);
</script>

<div class="source-control__composer">
	{#if warnings.failingModels.length > 0}
		<Alert variant="warning" title="Some models do not build">
			{warnings.failingModels.join(', ')}
		</Alert>
	{/if}
	{#if warnings.unsavedModels.length > 0}
		<Alert variant="warning" title="Unsaved slider values">
			The values you changed in {warnings.unsavedModels.join(', ')} will not be committed. Only updated defaults and
			library presets are in the repository, not user presets.
		</Alert>
	{/if}
	<form
		class="source-control__form"
		onsubmit={(e) => {
			e.preventDefault();
			void sourceControl.commit();
		}}
	>
		<textarea
			bind:value={sourceControl.commitMessage}
			rows={Math.min(sourceControl.commitMessage.split('\n').length, 6)}
			readonly={committing}
			onkeydown={submitOnCtrlEnter}
			placeholder="Commit message"
			aria-label="Commit message"
			class="source-control__message textarea-bordered textarea min-h-6 resize-none bg-base-100 py-0.75 text-xs leading-snug textarea-xs"
		></textarea>
		<button
			type="submit"
			class="btn btn-primary btn-xs"
			disabled={!canCommit}
			title="Commit the {count === 1 ? 'selected file' : `${count} selected files`}"
		>
			Commit
		</button>
	</form>
</div>
