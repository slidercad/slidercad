<script lang="ts">
	import type { Snippet } from 'svelte';
	import LucideInfo from '~icons/lucide/info';
	import Tooltip from './Tooltip.svelte';

	interface Props {
		text?: string;
		label?: string;
		class?: string;
		/** What to point at, in place of the info icon. */
		children?: Snippet;
		/** What the tooltip says, when that is more than text. */
		content?: Snippet;
		/** Makes the trigger a button that does this, named `actionLabel`, rather than one that toggles the tooltip. */
		onAction?: () => void;
		actionLabel?: string;
	}

	let { text = '', label = '', class: extraClass = '', children, content, onAction, actionLabel }: Props = $props();

	const tooltipId = $props.id();

	let triggerEl: HTMLButtonElement | undefined = $state();
	let open = $state(false);

	function show() {
		open = true;
	}

	function hide() {
		open = false;
	}

	function handleClick(e: MouseEvent) {
		e.preventDefault();
		e.stopPropagation();
		if (onAction) {
			hide();
			onAction();
		} else if (open) {
			hide();
		} else {
			show();
		}
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape' && open) {
			e.stopPropagation();
			hide();
			triggerEl?.blur();
		}
	}
</script>

<button
	bind:this={triggerEl}
	type="button"
	class={children
		? `inline-flex shrink-0 ${onAction ? 'cursor-pointer' : 'cursor-help'} items-center rounded focus-visible:outline-primary focus-visible:outline-solid ${extraClass}`
		: `inline-flex shrink-0 cursor-help items-center justify-center rounded-full p-0.5 text-base-content/45 hover:text-base-content/90 focus-visible:text-base-content focus-visible:outline-primary focus-visible:outline-solid ${extraClass}`}
	aria-label={actionLabel ?? (label ? `Description for ${label}` : 'Parameter description')}
	aria-describedby={open ? tooltipId : undefined}
	onmouseenter={show}
	onmouseleave={hide}
	onfocus={show}
	onblur={hide}
	onclick={handleClick}
	onkeydown={handleKeydown}
>
	{#if children}
		{@render children()}
	{:else}
		<LucideInfo class="h-3 w-3" aria-hidden="true" />
	{/if}
</button>

{#if open && triggerEl}
	<Tooltip id={tooltipId} anchor={triggerEl} onDismiss={hide}>
		{#if content}
			{@render content()}
		{:else}
			{text}
		{/if}
	</Tooltip>
{/if}
