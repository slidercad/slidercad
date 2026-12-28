<script lang="ts">
	/** One choice of a radio group, as a bordered card with a line of explanation under its label. */
	interface Props {
		/** The group's name, shared by its cards. */
		name: string;
		value: string;
		checked: boolean;
		label: string;
		hint?: string;
		/** Sets the label in the monospace font, as for a file extension. */
		mono?: boolean;
		onselect: () => void;
	}

	let { name, value, checked, label, hint = '', mono = false, onselect }: Props = $props();
</script>

<label
	class={`flex cursor-pointer items-start gap-2 rounded-box border p-2.5 text-xs transition-colors ${
		checked ? 'border-primary bg-primary/5' : 'border-base-300 bg-base-100 hover:border-base-content/25'
	}`}
>
	<input
		type="radio"
		{name}
		{value}
		{checked}
		onchange={onselect}
		class="radio mt-0.5 shrink-0 radio-xs radio-primary"
	/>
	<span class="min-w-0 leading-tight">
		<span class={mono ? 'block font-mono font-semibold' : 'block font-medium'}>{label}</span>
		{#if hint}
			<span class="hint mt-0.5 block">{hint}</span>
		{/if}
	</span>
</label>
