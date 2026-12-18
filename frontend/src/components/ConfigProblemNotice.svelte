<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';

	/**
	 * Says that config.json could not be read, so SliderCAD started with default settings, and
	 * where the user's old settings are. Shows nothing when there is no problem.
	 */
</script>

{#if studio.configProblem}
	{@const { error, backupPath } = studio.configProblem}
	<Alert variant="warning" title="Your settings could not be read" onDismiss={() => (studio.configProblem = null)}>
		<p class="break-words">SliderCAD started with default settings because config.json is damaged: {error}</p>
		{#if backupPath}
			<p>
				Your old settings are kept in <span class="path-text break-all">{backupPath}</span>. To get them back,
				close SliderCAD, fix that file and save it as config.json in the same folder.
			</p>
		{:else}
			<p>
				SliderCAD could not make a copy of the file. Copy config.json yourself before you change anything here,
				because saving any setting replaces it.
			</p>
		{/if}
	</Alert>
{/if}
