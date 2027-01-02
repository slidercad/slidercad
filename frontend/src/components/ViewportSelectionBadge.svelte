<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { formatSelectionChip, formatSelectionDetails } from '../lib/viewportSelection';
	import LucideMessageSquare from '~icons/lucide/message-square';
	import LucideSlash from '~icons/lucide/slash';
	import LucideSquare from '~icons/lucide/square';
	import XIcon from './XIcon.svelte';

	/**
	 * Shows the face or edge currently selected in the 3D viewport, with a shortcut to ask the AI agent about it
	 * and a button to clear the selection.
	 */
	let el = $derived(studio.selectedElement);
	let showPartName = $derived(studio.renderParts.length > 1 || Boolean(el?.reference));
	let label = $derived(el ? formatSelectionChip(el, showPartName) : '');
	let details = $derived(el ? formatSelectionDetails(el) : '');
</script>

{#if el}
	<div class="viewport-overlay viewport-selection-badge" role="group" aria-label="Viewport selection">
		<span class="viewport-selection-badge__label" title={details}>
			{#if el.kind === 'face'}
				<LucideSquare class="viewport-selection-badge__icon" aria-hidden="true" />
			{:else}
				<LucideSlash class="viewport-selection-badge__icon" aria-hidden="true" />
			{/if}
			<span class="truncate">{label}</span>
		</span>
		<span class="viewport-selection-badge__divider" aria-hidden="true"></span>
		<button
			type="button"
			class="viewport-overlay__button viewport-selection-badge__ask"
			title="Ask AI agent about this selection"
			onclick={() => studio.askAboutOpenModel()}
		>
			<LucideMessageSquare class="viewport-selection-badge__icon" aria-hidden="true" />
			<span>Ask</span>
		</button>
		<button
			type="button"
			class="viewport-overlay__button viewport-selection-badge__clear"
			aria-label="Clear selection"
			title="Clear selection (Esc)"
			onclick={() => studio.clearSelection()}
		>
			<XIcon class="viewport-selection-badge__icon" />
		</button>
	</div>
{/if}
