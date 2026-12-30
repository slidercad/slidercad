<script lang="ts">
	import type { Snippet } from 'svelte';
	import { widenToValue, type Bounds } from '../lib/dynamic';
	import { evaluateNumericInput, isLengthUnit } from '../lib/numberInput';
	import { stepNumber } from '../lib/params';
	import type { ParamField, ParamUpdateMode } from '../lib/types';

	/**
	 * A number, typed or stepped, with a slider under it when it has both limits. What is typed may be a
	 * calculation, or a length in another unit, and is worked out on Enter or on leaving the box. Limits do
	 * not hold it back: the slider and the stepper keep to them, but reach a value that is already past them.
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

	/** What was typed and is not settled yet, or null while the box shows the value. */
	let draft = $state<string | null>(null);
	let inputError = $state<string | null>(null);
	let errorId = $derived(`param-${field.path}-error`);

	function discardDraft() {
		draft = null;
		inputError = null;
	}

	// A value set elsewhere replaces what was being typed, as does another field taking this one's place.
	// `path` stands apart so that a new object for the same field does not count.
	let path = $derived(field.path);
	$effect(() => {
		void path;
		void shown;
		discardDraft();
	});

	function handleInput(typed: string) {
		draft = typed === shown ? null : typed;
		inputError = null;
	}

	/** The value that was typed, null for an emptied box, or why it cannot be used. */
	function evaluate(typed: string): { ok: true; value: number | null } | { ok: false; error: string } {
		if (typed.trim() !== '') {
			return evaluateNumericInput(typed, { isInt, allowLengthUnits: isLengthUnit(field.unit) });
		}
		// A required value that is not set yet may stay so.
		if (field.nullable || value === null) return { ok: true, value: null };
		return { ok: false, error: 'Enter a number' };
	}

	/** Settles what was typed. Text that cannot be used stays in the box, with the reason under it. */
	function commit(rebuild = false): boolean {
		const result = draft === null ? { ok: true as const, value } : evaluate(draft);
		if (!result.ok) {
			inputError = result.error;
			return false;
		}
		discardDraft();
		const canRebuild = rebuild && (result.value !== null || field.nullable);
		if (result.value !== value || canRebuild) onUpdate(field.path, result.value, 'immediate');
		return true;
	}

	function handleKeydown(e: KeyboardEvent & { currentTarget: HTMLInputElement }) {
		if (e.key === 'Enter') {
			e.preventDefault();
			if (commit(true)) e.currentTarget.blur();
		} else if (e.key === 'Escape') {
			if (draft === null) {
				e.currentTarget.blur();
				return;
			}
			e.preventDefault();
			e.stopPropagation();
			discardDraft();
		} else if ((e.key === 'ArrowUp' || e.key === 'ArrowDown') && draft === null) {
			e.preventDefault();
			handleStep(e.key === 'ArrowUp' ? 1 : -1);
		}
	}

	function handleStep(direction: -1 | 1) {
		discardDraft();
		onUpdate(field.path, stepNumber(value, direction, step, isInt, reach.min, reach.max), 'debounced');
	}

	function handleClear() {
		discardDraft();
		onUpdate(field.path, null, 'immediate');
	}

	function parseRange(raw: string): number | null {
		const number = isInt ? Math.round(Number(raw)) : Number(raw);
		return Number.isFinite(number) ? number : null;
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
		const number = parseRange(raw);
		if (number === null) return;
		discardDraft();
		if (pointerDown) dragged = true;
		onUpdate(field.path, number, pointerDown ? 'preview' : 'debounced');
	}

	function handleRangeChange(raw: string) {
		const number = parseRange(raw);
		const byPointer = pointerDown || dragged;
		pointerDown = false;
		dragged = false;
		if (byPointer && number !== null) onUpdate(field.path, number, 'immediate');
	}

	function handleRangePointerUp(raw: string) {
		pointerDown = false;
		// Dragged away and back to where it began, for which the browser fires no `change`.
		if (dragged && dragStart !== null && parseRange(raw) === dragStart) {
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
		const number = parseRange(raw);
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
				onclick={handleClear}
			>
				×
			</button>
		{/if}
		<div class="join w-28 items-center">
			{@render stepButton(-1, `Decrease ${field.label}`, '−')}
			<input
				id="param-{field.path}"
				aria-describedby={[describedBy, inputError && errorId].filter(Boolean).join(' ') || undefined}
				aria-invalid={inputError ? 'true' : undefined}
				type="text"
				autocomplete="off"
				spellcheck={false}
				value={draft ?? shown}
				{placeholder}
				class="input-bordered input join-item h-(--param-control-height) min-w-0 flex-1 px-1.5 text-center font-mono text-xs input-xs"
				class:input-error={Boolean(inputError)}
				oninput={(e) => handleInput(e.currentTarget.value)}
				onblur={() => {
					if (draft !== null) commit();
				}}
				onkeydown={handleKeydown}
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
{#if inputError}
	<div id={errorId} role="alert" class="hint hint--error">{inputError}</div>
{/if}
