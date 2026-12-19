<script lang="ts">
	import Tooltip from './Tooltip.svelte';

	/**
	 * The name of a parameter or group. Resting the pointer on it, or tapping it, shows the description.
	 * Point the control's `aria-describedby` at `descriptionId` so that screen readers read it too.
	 */
	interface Props {
		label: string;
		unit?: string;
		description?: string;
		descriptionId?: string;
		/** The ID of the control this names, when it is a single one. */
		for?: string;
		class?: string;
	}

	let {
		label,
		unit,
		description,
		descriptionId,
		for: controlId,
		class: className = 'leading-snug font-medium',
	}: Props = $props();

	/** Long enough that moving down the list of parameters does not flash every description. */
	const HOVER_DELAY_MS = 300;

	let labelEl: HTMLElement | undefined = $state();
	let open = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let touched = false;

	function hide() {
		clearTimeout(timer);
		open = false;
	}

	function handlePointerEnter(e: PointerEvent) {
		if (!description || e.pointerType === 'touch') return;
		clearTimeout(timer);
		timer = setTimeout(() => (open = true), HOVER_DELAY_MS);
	}

	function handlePointerDown(e: PointerEvent) {
		touched = e.pointerType === 'touch';
		hide();
	}

	function handleClick(e: MouseEvent) {
		if (!description || !touched) return;
		// A tap is how touch asks for the description, so it does not also use the control.
		if (controlId) e.preventDefault();
		open = true;
	}

	$effect(() => () => clearTimeout(timer));

	// A tap anywhere else closes a description that a tap opened.
	$effect(() => {
		if (!open) return;
		window.addEventListener('pointerdown', hide, true);
		return () => window.removeEventListener('pointerdown', hide, true);
	});
</script>

<svelte:element
	this={controlId ? 'label' : 'span'}
	bind:this={labelEl}
	for={controlId}
	role={controlId ? undefined : 'presentation'}
	class="min-w-0 text-xs break-words {description ? 'cursor-help' : ''} {className}"
	onpointerenter={handlePointerEnter}
	onpointerleave={(e: PointerEvent) => e.pointerType !== 'touch' && hide()}
	onpointerdown={handlePointerDown}
	onclick={handleClick}
>
	{label}{#if unit}<span class="ml-1 font-normal opacity-55">({unit})</span>{/if}
</svelte:element>
{#if description}
	<span id={descriptionId} hidden>{description}</span>
{/if}
{#if open && labelEl}
	<Tooltip anchor={labelEl} onDismiss={hide}>{description}</Tooltip>
{/if}
