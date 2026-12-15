<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * A labelled form control: the label, the control (children), and optional
	 * help text under the control. Spacing and help-text strength are
	 * --form-field-* tokens.
	 */
	interface Props {
		label: string;
		/** id of the control the label names; without one the label is plain text (a group heading). */
		for?: string;
		/** Help under the control: plain text, or a snippet when it needs markup. */
		help?: string | Snippet;
		/** Places the label to the left of the control on the same row. */
		inline?: boolean;
		children: Snippet;
	}

	let { label, for: controlId, help, inline = false, children }: Props = $props();
</script>

<div class="form-field" class:form-field--inline={inline}>
	{#if controlId}
		<label class="form-field__label" for={controlId}>{label}</label>
	{:else}
		<span class="form-field__label">{label}</span>
	{/if}
	<div class="form-field__body">
		{@render children()}
		{#if typeof help === 'function'}
			<p class="form-field__help">{@render help()}</p>
		{:else if help}
			<p class="form-field__help">{help}</p>
		{/if}
	</div>
</div>
