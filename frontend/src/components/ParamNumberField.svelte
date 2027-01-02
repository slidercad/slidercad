<script lang="ts">
	import type { Snippet } from 'svelte';
	import LucideLink from '~icons/lucide/link';
	import LucidePlus from '~icons/lucide/plus';
	import LucideUnlink from '~icons/lucide/unlink';
	import LucideVariable from '~icons/lucide/variable';
	import { dropdownMenu } from '../lib/dropdownMenu';
	import { widenToValue, type Bounds } from '../lib/dynamic';
	import { errorMessage } from '../lib/errors';
	import { iconButtonClass } from '../lib/iconButton';
	import { evaluateNumericInput, isLengthUnit } from '../lib/numberInput';
	import { stepNumber } from '../lib/params';
	import type { ParamField, ParamUpdateMode, VariableEntry } from '../lib/types';
	import {
		formatVariableValue,
		isVariableCompatibleWithField,
		parseVariableLinkInput,
		validateVariableName,
	} from '../lib/variables';
	import Badge from './Badge.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * A number, typed or stepped, with a slider under it when it has both limits. What is typed may be a
	 * calculation, a length in another unit, or `=var_name` to link to a user variable, and is worked out
	 * on Enter or on leaving the box. Limits do not hold it back: the slider and the stepper keep to them,
	 * but reach a value that is already past them.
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
		/** Whether this field can link to a global user variable. */
		linkable?: boolean;
		/** Name of the variable currently linked to this field, if any. */
		linkedVar?: string;
		/** Live validation error for the linked variable (e.g. removed or became non-integer externally). */
		linkError?: string;
		/** Available global user variables for linking. */
		variables?: readonly VariableEntry[];
		describedBy?: string;
		/** The name, with the buttons after it. */
		heading: Snippet;
		onUpdate: (path: string, value: unknown, mode?: ParamUpdateMode) => void;
		onLinkVariable?: (path: string, varName: string) => string | null | void;
		onUnlinkVariable?: (path: string) => void;
		onCreateAndLinkVariable?: (
			path: string,
			name: string,
			value: number,
			unit?: string,
			description?: string,
		) => Promise<void> | void;
		onOpenVariables?: (focusName?: string) => void;
		/** Called when Enter is pressed on an untouched linked field to rebuild without breaking the link. */
		onRebuild?: () => void;
		/** Called when a drag ends where it began, so that what it previewed is undone. */
		onPreviewCommit?: () => void;
	}

	let {
		field,
		value,
		bounds,
		placeholder,
		inSpec,
		linkable = false,
		linkedVar,
		linkError,
		variables = [],
		describedBy,
		heading,
		onUpdate,
		onLinkVariable,
		onUnlinkVariable,
		onCreateAndLinkVariable,
		onOpenVariables,
		onRebuild,
		onPreviewCommit,
	}: Props = $props();

	let isInt = $derived(field.type === 'int');
	let step = $derived(field.step ?? (isInt ? 1 : 0.1));
	let hasRange = $derived(bounds.min !== undefined && bounds.max !== undefined);
	let reach = $derived(widenToValue(bounds, value));
	let shown = $derived(value === null ? '' : String(value));
	let showLinkMenu = $derived(linkable && Boolean(onLinkVariable || onCreateAndLinkVariable || onOpenVariables));

	/** What was typed and is not settled yet, or null while the box shows the value. */
	let draft = $state<string | null>(null);
	/** Whether the user typed into the box since the last settle, even if the text matches `shown`. */
	let userEdited = $state(false);
	let inputError = $state<string | null>(null);
	let errorId = $derived(`param-${field.path}-error`);
	let activeError = $derived(inputError ?? linkError ?? null);

	// Inline "Create variable from value" form state
	let creatingVar = $state(false);
	let createName = $state('');
	let createValue = $state('');
	let createUnit = $state('');
	let createError = $state('');
	let createBusy = $state(false);
	let createNameEl: HTMLInputElement | undefined = $state();

	function discardDraft() {
		draft = null;
		userEdited = false;
		inputError = null;
	}

	// A value set elsewhere replaces what was being typed, as does another field taking this one's place.
	// `path` stands apart so that a new object for the same field does not count.
	let path = $derived(field.path);
	$effect(() => {
		void path;
		void shown;
		void linkedVar;
		discardDraft();
	});

	$effect(() => {
		void path;
		creatingVar = false;
		createError = '';
	});

	function handleInput(typed: string) {
		userEdited = true;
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
		if (draft !== null && linkable) {
			const parsed = parseVariableLinkInput(draft);
			if (parsed.isLink) {
				if (!parsed.ok) {
					inputError = parsed.error;
					return false;
				}
				const matched = variables.find((v) => v.name === parsed.name);
				if (!matched) {
					inputError = `Unknown variable "${parsed.name}"`;
					return false;
				}
				const compatErr = isVariableCompatibleWithField(matched, field);
				if (compatErr) {
					inputError = compatErr;
					return false;
				}
				const err = onLinkVariable?.(field.path, parsed.name);
				if (typeof err === 'string' && err) {
					inputError = err;
					return false;
				}
				discardDraft();
				return true;
			}
		}

		const result = draft === null ? { ok: true as const, value } : evaluate(draft);
		if (!result.ok) {
			inputError = result.error;
			return false;
		}
		const edited = userEdited;
		discardDraft();
		if (linkedVar && !edited) {
			if (rebuild) onRebuild?.();
			return true;
		}
		const breaksLink = Boolean(linkedVar) && edited;
		const canRebuild = rebuild && (result.value !== null || field.nullable);
		if (result.value !== value || breaksLink || canRebuild) onUpdate(field.path, result.value, 'immediate');
		return true;
	}

	function handleKeydown(e: KeyboardEvent & { currentTarget: HTMLInputElement }) {
		if (e.key === 'Enter') {
			e.preventDefault();
			if (commit(true)) e.currentTarget.blur();
		} else if (e.key === 'Escape') {
			if (draft === null && !userEdited) {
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

	function openCreateForm() {
		creatingVar = true;
		createName = '';
		createValue = String(value ?? 0);
		createUnit = field.unit ?? '';
		createError = '';
		queueMicrotask(() => createNameEl?.focus());
	}

	function cancelCreateForm() {
		if (createBusy) return;
		creatingVar = false;
		createError = '';
	}

	async function submitCreateVariable(e: SubmitEvent) {
		e.preventDefault();
		if (!onCreateAndLinkVariable || createBusy) return;
		const trimmedName = createName.trim();
		const nameErr = validateVariableName(trimmedName);
		if (nameErr) {
			createError = nameErr;
			createNameEl?.focus();
			return;
		}
		if (variables.some((v) => v.name === trimmedName)) {
			createError = `Variable "${trimmedName}" already exists`;
			createNameEl?.focus();
			return;
		}
		const valRes = evaluateNumericInput(createValue, { isInt, allowLengthUnits: false });
		if (!valRes.ok) {
			createError = valRes.error;
			return;
		}
		createBusy = true;
		createError = '';
		try {
			await onCreateAndLinkVariable(field.path, trimmedName, valRes.value, createUnit.trim() || undefined);
			creatingVar = false;
		} catch (err) {
			createError = errorMessage(err);
		} finally {
			createBusy = false;
		}
	}

	function pickVariable(varName: string) {
		const err = onLinkVariable?.(field.path, varName);
		if (typeof err === 'string' && err) inputError = err;
		else discardDraft();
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
				aria-describedby={[describedBy, activeError && errorId].filter(Boolean).join(' ') || undefined}
				aria-invalid={activeError ? 'true' : undefined}
				type="text"
				autocomplete="off"
				spellcheck={false}
				value={draft ?? shown}
				{placeholder}
				class="input-bordered input join-item h-(--param-control-height) min-w-0 flex-1 px-1.5 text-center font-mono text-xs input-xs"
				class:input-error={Boolean(activeError)}
				oninput={(e) => handleInput(e.currentTarget.value)}
				onblur={() => {
					if (draft !== null || (linkedVar && userEdited)) commit();
				}}
				onkeydown={handleKeydown}
			/>
			{@render stepButton(1, `Increase ${field.label}`, '+')}
		</div>
		{#if showLinkMenu}
			<div class="dropdown dropdown-end" {@attach dropdownMenu}>
				<div
					tabindex="0"
					role="button"
					class="{iconButtonClass({
						size: 'xs',
					})} h-(--param-control-height) w-(--param-control-height) {linkedVar
						? linkError
							? 'text-error'
							: 'text-primary-text'
						: 'opacity-55 hover:opacity-100'}"
					title={linkedVar ? `Linked to =${linkedVar}` : 'Link to a variable'}
					aria-label="Variable link for {field.label}"
				>
					<LucideLink aria-hidden="true" />
				</div>
				<ul class="menu-list dropdown-content max-h-72 w-56 overflow-y-auto">
					{#if linkedVar}
						<li class="flex items-center justify-between gap-2 px-2 py-1 text-2xs opacity-75">
							<span class="truncate font-mono">={linkedVar}</span>
							{#if value !== null}
								<span class="shrink-0 font-mono">
									{formatVariableValue({ value, unit: field.unit })}
								</span>
							{/if}
						</li>
						{#if onUnlinkVariable}
							<li>
								<MenuItem
									label="Unlink variable"
									icon={LucideUnlink}
									onclick={() => onUnlinkVariable(field.path)}
								/>
							</li>
						{/if}
						{#if onOpenVariables}
							<li>
								<MenuItem
									label="Edit in Variables…"
									icon={LucideVariable}
									onclick={() => onOpenVariables(linkedVar)}
								/>
							</li>
						{/if}
						<li class="my-1 border-t border-base-300" aria-hidden="true"></li>
					{/if}
					{#if variables.length > 0 && onLinkVariable}
						{#each variables as variable (variable.name)}
							{@const compatErr = isVariableCompatibleWithField(variable, field)}
							<li>
								<MenuItem
									label={variable.name}
									selected={linkedVar === variable.name}
									disabled={Boolean(compatErr)}
									title={compatErr ?? (variable.description || undefined)}
									onclick={() => pickVariable(variable.name)}
								>
									{#snippet trailing()}
										<span class="shrink-0 font-mono text-2xs opacity-65">
											{compatErr ? 'Whole number only' : formatVariableValue(variable)}
										</span>
									{/snippet}
								</MenuItem>
							</li>
						{/each}
						<li class="my-1 border-t border-base-300" aria-hidden="true"></li>
					{/if}
					{#if onCreateAndLinkVariable}
						<li>
							<MenuItem label="Create variable from value…" icon={LucidePlus} onclick={openCreateForm} />
						</li>
					{/if}
					{#if onOpenVariables}
						<li>
							<MenuItem
								label="Manage Variables…"
								icon={LucideVariable}
								onclick={() => onOpenVariables()}
							/>
						</li>
					{/if}
				</ul>
			</div>
		{/if}
	</div>
</div>
{#if linkedVar}
	<div class="mt-0.5 flex min-w-0 items-center gap-1">
		<Badge
			tone={linkError ? 'error' : 'primary'}
			size="compact"
			class="max-w-full gap-1 font-mono"
			title={`Linked to variable ${linkedVar}${value !== null ? ` (${formatVariableValue({ value, unit: field.unit })})` : ''}`}
		>
			<LucideLink class="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
			<span class="truncate">={linkedVar}</span>
		</Badge>
	</div>
{/if}
{#if creatingVar}
	<form
		class="mt-1.5 space-y-1.5 rounded-box border border-base-300 bg-base-200/70 p-2"
		aria-label="Create variable for {field.label}"
		onsubmit={submitCreateVariable}
		novalidate
	>
		<div class="flex items-center justify-between gap-1 text-2xs font-medium opacity-80">
			<span>New variable</span>
			<span class="font-mono opacity-70">{createValue}{createUnit ? ` ${createUnit}` : ''}</span>
		</div>
		<input
			bind:this={createNameEl}
			type="text"
			autocomplete="off"
			spellcheck={false}
			bind:value={createName}
			oninput={() => {
				if (createError) createError = '';
			}}
			onkeydown={(e) => {
				if (e.key === 'Escape') {
					e.preventDefault();
					e.stopPropagation();
					cancelCreateForm();
				}
			}}
			placeholder="variable_name"
			aria-label="Variable name"
			disabled={createBusy}
			class="input-bordered input w-full font-mono text-xs input-xs"
			class:input-error={Boolean(createError)}
		/>
		{#if createError}
			<div role="alert" class="hint hint--error">{createError}</div>
		{/if}
		<div class="flex items-center justify-end gap-1">
			<button type="button" class="btn btn-ghost btn-xs" disabled={createBusy} onclick={cancelCreateForm}>
				Cancel
			</button>
			<button type="submit" class="btn btn-primary btn-xs" disabled={createBusy}>
				{#if createBusy}
					<span class="loading loading-xs loading-spinner"></span>
				{:else}
					Create &amp; Link
				{/if}
			</button>
		</div>
	</form>
{/if}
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
{#if activeError}
	<div id={errorId} role="alert" class="hint hint--error">{activeError}</div>
{/if}
