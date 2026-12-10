<script lang="ts">
	import * as api from '../lib/api';
	import { studio } from '../lib/studioState.svelte';
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';

	/**
	 * The export folder setting, shared by Settings → General and the setup wizard.
	 * Empty means SliderCAD's default folder, shown as the placeholder.
	 */
	interface Props {
		value: string;
		id: string;
		disabled?: boolean;
		/** Called when the user finishes editing (blur, Enter, or a folder chosen in Browse…). */
		oncommit?: () => void;
		onerror?: (message: string) => void;
	}

	let { value = $bindable(), id, disabled = false, oncommit, onerror }: Props = $props();

	// A browser downloads exports directly, so there the folder only feeds scripts.
	const help = $derived(
		studio.hasDesktop
			? 'Where exported STEP, STL and 3MF files are saved.'
			: 'Exports download through your browser. This folder is only what get_exports_dir() returns to scripts.',
	);

	async function browse(): Promise<void> {
		try {
			const resp = await api.browseExportDir(value || studio.resolvedExportDir);
			if (!resp.cancelled && resp.path) {
				value = resp.path;
				oncommit?.();
			}
		} catch (err) {
			onerror?.(err instanceof Error ? err.message : String(err));
		}
	}
</script>

<FormField label="Export Folder (optional)" for={id} {help}>
	<PathInput
		bind:value
		{id}
		{disabled}
		placeholder={studio.defaultExportDir}
		onaction={studio.hasDesktop ? () => void browse() : undefined}
		onblur={oncommit}
		onkeydown={(e) => {
			if (e.key === 'Enter') {
				e.preventDefault();
				(e.currentTarget as HTMLInputElement).blur();
			}
		}}
	/>
</FormField>
