<script lang="ts">
	import * as api from '../lib/api';
	import { errorMessage } from '../lib/errors';
	import FormField from './FormField.svelte';
	import PathInput from './PathInput.svelte';

	/**
	 * The export folder setting, shared by Settings → General and the setup wizard.
	 * It always holds a folder: saving it blank restores the default one. Desktop
	 * only: in a browser, exports download instead.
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

	async function browse(): Promise<void> {
		try {
			const resp = await api.browseExportDir(value);
			if (!resp.cancelled && resp.path) {
				value = resp.path;
				oncommit?.();
			}
		} catch (err) {
			onerror?.(errorMessage(err));
		}
	}
</script>

<FormField label="Export Folder" for={id} help="Where exported STEP, STL and 3MF files are saved.">
	<PathInput
		bind:value
		{id}
		{disabled}
		onaction={() => void browse()}
		onblur={oncommit}
		onkeydown={(e) => {
			if (e.key === 'Enter') {
				e.preventDefault();
				(e.currentTarget as HTMLInputElement).blur();
			}
		}}
	/>
</FormField>
