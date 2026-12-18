<script lang="ts">
	/**
	 * A monospace text box for a path or file name. It can end in a fixed suffix
	 * (a file extension) and/or a joined button (Browse…, Check, Add); the button
	 * shows only when `onaction` is given, so callers decide when it applies (a
	 * folder dialog exists only on the desktop).
	 */
	interface Props {
		value: string;
		id?: string;
		/** Accessible name, when no FormField label points at `id`. */
		label?: string;
		placeholder?: string;
		/** `xs` for compact lists such as the setup wizard; `sm` for forms. */
		size?: 'xs' | 'sm';
		disabled?: boolean;
		/** Shows a path the user copies rather than edits. */
		readonly?: boolean;
		/** Fixed text after the box, such as ".py". */
		suffix?: string;
		actionLabel?: string;
		actionDisabled?: boolean;
		onaction?: () => void;
		oninput?: () => void;
		onblur?: () => void;
		onkeydown?: (e: KeyboardEvent) => void;
	}

	let {
		value = $bindable(),
		id,
		label,
		placeholder,
		size = 'sm',
		disabled = false,
		readonly = false,
		suffix,
		actionLabel = 'Browse…',
		actionDisabled = false,
		onaction,
		oninput,
		onblur,
		onkeydown,
	}: Props = $props();

	let inputClass = $derived(size === 'xs' ? 'input-xs text-2xs' : 'input-sm text-xs');
	// Pressing the joined button must not blur the box first: blur commits the
	// typed value, which can disable the button before its click lands.
	function keepInputFocus(e: MouseEvent): void {
		e.preventDefault();
	}

	let buttonClass = $derived(size === 'xs' ? 'btn-xs' : 'btn-sm');
</script>

<div class="join w-full">
	<input
		{id}
		type="text"
		bind:value
		{disabled}
		{readonly}
		{placeholder}
		aria-label={label}
		class="input-bordered input join-item min-w-0 flex-1 font-mono {inputClass}"
		{oninput}
		{onblur}
		{onkeydown}
	/>
	{#if suffix}
		<span
			class="join-item inline-flex items-center border border-l-0 border-(--field-border-color) bg-base-200 px-3 font-mono opacity-75 select-none {inputClass}"
		>
			{suffix}
		</span>
	{/if}
	{#if onaction}
		<button
			type="button"
			class="btn join-item btn-neutral {buttonClass}"
			disabled={disabled || actionDisabled}
			onclick={onaction}
			onmousedown={keepInputFocus}
		>
			{actionLabel}
		</button>
	{/if}
</div>
