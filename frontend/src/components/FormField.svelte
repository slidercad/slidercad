<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * A labelled form control: the label, optional help text under it, then the
	 * control (children). Spacing and help-text strength are --form-field-* tokens.
	 */
	interface Props {
		label: string;
		/** id of the control the label names; without one the label is plain text (a group heading). */
		for?: string;
		/** Help under the label: plain text, or a snippet when it needs markup. */
		help?: string | Snippet;
		children: Snippet;
	}

	let { label, for: controlId, help, children }: Props = $props();
</script>

<div class="form-field">
	<div class="form-field__head">
		{#if controlId}
			<label class="form-field__label" for={controlId}>{label}</label>
		{:else}
			<span class="form-field__label">{label}</span>
		{/if}
		{#if typeof help === 'function'}
			<p class="form-field__help">{@render help()}</p>
		{:else if help}
			<p class="form-field__help">{help}</p>
		{/if}
	</div>
	{@render children()}
</div>
