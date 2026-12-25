<script lang="ts">
	import type { Snippet } from 'svelte';
	import { widenToValue, type Bounds } from '../lib/dynamic';
	import { stepNumber } from '../lib/params';
	import type { ParamField, ParamUpdateMode } from '../lib/types';

	/**
	 * A number, typed or stepped, with a slider under it when it has both limits. What is typed is held to
	 * the field's fixed limits only. The slider and the stepper keep to the model's own limits as well, but
	 * reach a value that is already past them.
	 */
	interface Props {
		field: ParamField;
		value: number | null;
		/** The limits that apply now, the model's own among them. */
		bounds: Bounds;
		/** Shown in the box while it has no value. */
		placeholder: string;
		/** Inside a standalone spec editor, where a value may be required. */
		inSpec: boolean;
		describedBy?: string;
		/** The name, with the buttons after it. */
		heading: Snippet;
		onUpdate: (path: string, value: unknown, mode?: ParamUpdateMode) => void;
		/** Called when a drag ends where it began, so that what it previewed is undone. */
		onPreviewCommit?: () => void;
	}

	let { field, value, bounds, placeholder, inSpec, describedBy, heading, onUpdate, onPreviewCommit }: Props =
		$props();

	let isInt = $derived(field.type === 'int');
	let step = $derived(field.step ?? (isInt ? 1 : 0.1));
	let hasRange = $derived(bounds.min !== undefined && bounds.max !== undefined);
	let reach = $derived(widenToValue(bounds, value));
	let shown = $derived(value === null ? '' : String(value));

	function parse(raw: string): number | null {
		const number = isInt ? Math.round(Number(raw)) : Number(raw);
		return Number.isFinite(number) ? number : null;
	}

	function handleInput(raw: string) {
		const typed = raw.trim();
		if (typed === '') {
			if (field.nullable) onUpdate(field.path, null, 'debounced');
			return;
		}
		const number = parse(typed);
		if (number !== null) onUpdate(field.path, number, 'debounced');
	}

	/** Settles what was typed: held to the fixed limits, or back to the value when it is no number. */
	function commit(input: HTMLInputElement, rebuild = false) {
		const typed = input.value.trim();
		// The browser reports text that is no number as an empty box that is not valid.
		if (typed === '' && field.nullable && input.validity.valid) {
			if (value !== null || rebuild) onUpdate(field.path, null, 'immediate');
			input.value = '';
			return;
		}
		let number = typed === '' ? null : parse(typed);
		if (number === null) {
			input.value = shown;
			return;
		}
		if (field.min !== undefined && Number.isFinite(field.min)) number = Math.max(field.min, number);
		if (field.max !== undefined && Number.isFinite(field.max)) number = Math.min(field.max, number);
		input.value = String(number);
		if (number !== value || rebuild) onUpdate(field.path, number, 'immediate');
	}

	function handleStep(direction: -1 | 1) {
		onUpdate(field.path, stepNumber(value, direction, step, isInt, reach.min, reach.max), 'debounced');
	}

	// A drag of the slider shows its values as it goes, and builds the model only when it ends.
	let pointerDown = false;
	let dragged = false;
	let dragStart: number | null = null;

	function handleRangePointerDown() {
		pointerDown = true;
		dragged = false;
		dragStart = value;
	}

	function handleRangeKeydown() {
		pointerDown = false;
		dragged = false;
	}

	function handleRangeInput(raw: string) {
		const number = parse(raw);
		if (number === null) return;
		if (pointerDown) dragged = true;
		onUpdate(field.path, number, pointerDown ? 'preview' : 'debounced');
	}

	function handleRangeChange(raw: string) {
		const number = parse(raw);
		const byPointer = pointerDown || dragged;
		pointerDown = false;
		dragged = false;
		if (byPointer && number !== null) onUpdate(field.path, number, 'immediate');
	}

	function handleRangePointerUp(raw: string) {
		pointerDown = false;
		// Dragged away and back to where it began, for which the browser fires no `change`.
		if (dragged && dragStart !== null && parse(raw) === dragStart) {
			dragged = false;
			onPreviewCommit?.();
		}
	}

	/** The drag was cut short, by the system or by the slider losing the focus. */
	function handleRangeCancel(raw: string) {
		const wasDragged = dragged;
		pointerDown = false;
		dragged = false;
		if (!wasDragged) return;
		const number = parse(raw);
		if (number !== null) onUpdate(field.path, number, 'immediate');
		else onPreviewCommit?.();
	}
</script>

{#snippet stepButton(direction: -1 | 1, label: string, glyph: string)}
	<button
		type="button"
		class="btn join-item h-(--param-control-height) min-h-0 w-6 shrink-0 border border-(--field-border-color) btn-ghost px-0 font-mono text-xs leading-none btn-xs"
		aria-label={label}
		onclick={() => handleStep(direction)}
	>
		{glyph}
	</button>
{/snippet}

<div class="flex min-w-0 flex-col justify-between gap-1 @[240px]:flex-row @[240px]:items-center @[240px]:gap-2">
	<div class="flex min-w-0 flex-1 items-center gap-1">
		{@render heading()}
	</div>
	<div class="flex shrink-0 items-center gap-1 self-end @[240px]:self-auto">
		{#if field.nullable && value !== null}
			<button
				type="button"
				class="btn h-(--param-control-height) min-h-0 w-5 btn-ghost px-0 text-xs opacity-60 btn-xs hover:opacity-100"
				title={inSpec ? 'Clear value' : 'Reset to Auto'}
				aria-label={inSpec ? `Clear ${field.label}` : `Reset ${field.label} to Auto`}
				onclick={() => onUpdate(field.path, null, 'immediate')}
			>
				×
			</button>
		{/if}
		<div class="join w-28 items-center">
			{@render stepButton(-1, `Decrease ${field.label}`, '−')}
			<input
				id="param-{field.path}"
				aria-describedby={describedBy}
				type="number"
				value={shown}
				{placeholder}
				{step}
				min={field.min}
				max={field.max}
				class="input-bordered no-spinner input join-item h-(--param-control-height) min-w-0 flex-1 px-1.5 text-center font-mono text-xs input-xs"
				oninput={(e) => handleInput(e.currentTarget.value)}
				onblur={(e) => commit(e.currentTarget)}
				onkeydown={(e) => {
					if (e.key !== 'Enter') return;
					e.preventDefault();
					commit(e.currentTarget, true);
					e.currentTarget.blur();
				}}
			/>
			{@render stepButton(1, `Increase ${field.label}`, '+')}
		</div>
	</div>
</div>
{#if hasRange}
	<input
		type="range"
		aria-label={field.label}
		min={reach.min}
		max={reach.max}
		{step}
		value={value ?? reach.min ?? 0}
		class="param-range range mt-1 w-full range-primary range-xs"
		class:opacity-40={field.nullable && value === null}
		onpointerdown={handleRangePointerDown}
		onkeydown={handleRangeKeydown}
		oninput={(e) => handleRangeInput(e.currentTarget.value)}
		onchange={(e) => handleRangeChange(e.currentTarget.value)}
		onpointerup={(e) => handleRangePointerUp(e.currentTarget.value)}
		onpointercancel={(e) => handleRangeCancel(e.currentTarget.value)}
		onblur={(e) => handleRangeCancel(e.currentTarget.value)}
	/>
{/if}
