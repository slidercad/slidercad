<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import DialogShell from './DialogShell.svelte';
	import VariablesManager from './VariablesManager.svelte';

	let busy = $state(false);
	let manager: { cancelActiveInline: () => boolean } | undefined = $state();

	function closeModal() {
		if (busy) return;
		studio.variables.closeModal();
	}

	function handleCancel() {
		if (busy) return;
		if (manager?.cancelActiveInline()) return;
		closeModal();
	}
</script>

<DialogShell
	open={studio.variables.modalOpen}
	title="Manage Variables"
	subtitle="Shared numeric values across your models"
	{busy}
	width="w-[36rem]"
	draggable
	resizable
	storageKey="manage-variables"
	onclose={closeModal}
	oncancel={handleCancel}
>
	<VariablesManager bind:this={manager} mode="modal" onNavigate={closeModal} onBusyChange={(b) => (busy = b)} />
</DialogShell>
