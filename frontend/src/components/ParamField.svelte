<script lang="ts">
	import PresetPicker from './PresetPicker.svelte';
	import InfoTooltip from './InfoTooltip.svelte';
	import ParamListField from './ParamListField.svelte';
	import Self from './ParamField.svelte';
	import {
		deepClone,
		evaluateWhen,
		getGroupDefaultsForField,
		getParamByPath,
		isPlainObject,
		paramsEqual,
		resolveComponentPresetParams,
		setParamByPath,
		stepNumber,
	} from '../lib/params';
	import type { ComponentPresetBundle, ParamField, ParamsRecord, ParamUpdateMode } from '../lib/types';

	interface Props {
		field: ParamField;
		rootParams: ParamsRecord;
		groupParams: ParamsRecord;
		presetDefaults: ParamsRecord;
		components?: Record<string, ComponentPresetBundle>;
		externalComponentLibraries?: Record<string, string>;
		selectedComponentPresets?: Record<string, string>;
		presetComponentPresets?: Record<string, string>;
		onUpdate: (path: string, value: unknown, mode?: ParamUpdateMode) => void;
		onPreviewCommit?: () => void;
		onToggleNullableGroup?: (path: string, field: ParamField, enabled: boolean) => void;
		onSelectComponentPreset?: (path: string, componentId: string, presetKey: string) => void;
		onResetComponentGroup?: (path: string, componentId: string) => void;
		onOpenComponent?: (componentId: string) => void;
	}

	let {
		field,
		rootParams,
		groupParams,
		presetDefaults,
		components = {},
		externalComponentLibraries = {},
		selectedComponentPresets = {},
		presetComponentPresets = {},
		onUpdate,
		onPreviewCommit,
		onToggleNullableGroup,
		onSelectComponentPreset,
		onResetComponentGroup,
		onOpenComponent,
	}: Props = $props();

	let isVisible = $derived(evaluateWhen(field.when, rootParams, groupParams));

	// For group fields
	let toggleChild = $derived(
		field.type === 'group' && !field.nullable
			? (field.children?.find((c) => c.name === 'enabled' && c.type === 'bool' && !c.nullable) ?? null)
			: null,
	);
	let isNullableGroup = $derived(field.type === 'group' && Boolean(field.nullable));
	let isToggleableGroup = $derived(toggleChild !== null || isNullableGroup);

	let bodyChildren = $derived(
		field.type === 'group'
			? (field.children ?? []).filter((c) => !c.hidden && !(toggleChild && c.name === toggleChild.name))
			: [],
	);

	let rawCurrentValue = $derived(getParamByPath(rootParams, field.path));
	let currentValue = $derived(rawCurrentValue !== undefined ? rawCurrentValue : field.default);
	let rawPresetDefaultValue = $derived(getParamByPath(presetDefaults, field.path));
	let presetDefaultValue = $derived(rawPresetDefaultValue !== undefined ? rawPresetDefaultValue : field.default);
	let isModified = $derived(field.type !== 'group' && !paramsEqual(currentValue, presetDefaultValue));

	let childGroupParams = $derived<ParamsRecord>(
		isPlainObject(currentValue) ? currentValue : getGroupDefaultsForField(field),
	);

	let toggleChecked = $derived(
		toggleChild
			? Boolean(getParamByPath(rootParams, toggleChild.path))
			: isNullableGroup
				? currentValue !== null && currentValue !== undefined
				: true,
	);
	let toggleDefaultValue = $derived(
		toggleChild
			? Boolean(getParamByPath(presetDefaults, toggleChild.path))
			: isNullableGroup
				? presetDefaultValue !== null && presetDefaultValue !== undefined
				: true,
	);
	let isToggleModified = $derived(isToggleableGroup && toggleChecked !== toggleDefaultValue);

	// Component-backed group state
	let componentId = $derived(field.type === 'group' ? (field.component_id ?? '') : '');
	let isSpecLink = $derived(field.component_role === 'spec');
	let linkKindLabel = $derived(isSpecLink ? 'Spec' : 'Component');
	let componentExternalLibrary = $derived(componentId ? (externalComponentLibraries[componentId] ?? '') : '');
	let componentLabel = $derived(field.component_name || field.label);
	let componentActionTitle = $derived(
		componentExternalLibrary
			? `Open ${componentLabel} ${isSpecLink ? 'spec' : 'component'} (from ${componentExternalLibrary})`
			: `Open ${componentLabel} ${isSpecLink ? 'spec' : 'component'}`,
	);
	let componentBundle = $derived<ComponentPresetBundle | null>(
		componentId && components[componentId] ? components[componentId] : null,
	);
	let activeComponentPresetKey = $derived(componentId ? selectedComponentPresets[field.path] || 'default' : '');
	let savedComponentPresetKey = $derived(componentId ? presetComponentPresets[field.path] || 'default' : '');
	let activeComponentPreset = $derived(
		componentBundle?.presets.find((p) => p.key === activeComponentPresetKey) ?? null,
	);
	let isMissingComponentPreset = $derived(
		Boolean(
			componentId
			&& componentBundle
			&& activeComponentPresetKey
			&& activeComponentPresetKey !== 'default'
			&& !activeComponentPreset,
		),
	);
	let componentPresetBaseline = $derived.by<ParamsRecord | null>(() => {
		if (!componentId) return null;
		return resolveComponentPresetParams(
			componentId,
			activeComponentPresetKey,
			getGroupDefaultsForField(field),
			components,
			undefined,
			field.pinned_params,
		);
	});
	let isComponentGroupOverridden = $derived.by(() => {
		if (!componentId || !toggleChecked || !isPlainObject(currentValue) || componentPresetBaseline === null) {
			return false;
		}
		const visibleChildren = (field.children ?? []).filter((c) => !c.hidden);
		if (visibleChildren.length === 0) return false;
		return visibleChildren.some((c) => !paramsEqual(currentValue[c.name], componentPresetBaseline[c.name]));
	});
	let isComponentPresetRefModified = $derived(
		Boolean(componentId && toggleChecked && activeComponentPresetKey !== savedComponentPresetKey),
	);
	let childPresetDefaults = $derived.by<ParamsRecord>(() => {
		if (componentId && componentPresetBaseline !== null) {
			return setParamByPath(presetDefaults, field.path, componentPresetBaseline);
		}
		return presetDefaults;
	});

	function formatValueForLabel(value: unknown, targetField: ParamField): string {
		if (value === null || value === undefined) return 'Auto';
		if (targetField.type === 'list' && Array.isArray(value)) {
			return `${value.length} ${value.length === 1 ? 'item' : 'items'}`;
		}
		if (targetField.type === 'bool') return value ? 'On' : 'Off';
		if (targetField.type === 'int' || targetField.type === 'float') {
			return targetField.unit ? `${value} ${targetField.unit}` : String(value);
		}
		if (typeof value === 'string') {
			return value === '' ? 'empty' : `"${value}"`;
		}
		if (typeof value === 'object') {
			return JSON.stringify(value);
		}
		return String(value);
	}

	let resetActionLabel = $derived(`Reset ${field.label} to ${formatValueForLabel(presetDefaultValue, field)}`);
	let toggleResetActionLabel = $derived(`Reset Enable ${field.label} to ${toggleDefaultValue ? 'On' : 'Off'}`);

	interface ReadonlyValueEntry {
		path: string;
		label: string;
		value: string;
	}

	let hiddenValueEntries = $derived.by<ReadonlyValueEntry[]>(() => {
		if (field.type !== 'group' || !componentId || bodyChildren.length > 0) return [];
		const entries: ReadonlyValueEntry[] = [];
		const collect = (list: ParamField[], groupObj: ParamsRecord, labelPrefix: string) => {
			for (const child of list) {
				if (!evaluateWhen(child.when, rootParams, groupObj)) continue;
				const raw = groupObj[child.name];
				const val = raw !== undefined ? raw : child.default;
				const fullLabel = labelPrefix ? `${labelPrefix} · ${child.label}` : child.label;
				if (child.type === 'group') {
					if (val === null || val === undefined) {
						entries.push({ path: child.path, label: fullLabel, value: 'Off' });
					} else if (isPlainObject(val)) {
						collect(child.children ?? [], val, fullLabel);
					}
					continue;
				}
				entries.push({
					path: child.path,
					label: fullLabel,
					value: formatValueForLabel(val, child),
				});
			}
		};
		collect(field.children ?? [], childGroupParams, '');
		return entries;
	});

	let detailsOpen = $state(true);
	let lastToggleState = $state<boolean | null>(null);
	let valuesPeekOpen = $state(false);

	$effect(() => {
		if (field.type === 'group' && isToggleableGroup) {
			if (lastToggleState === null || lastToggleState !== toggleChecked) {
				detailsOpen = toggleChecked;
				lastToggleState = toggleChecked;
			}
		}
	});

	// Numeric helpers
	let isInt = $derived(field.type === 'int');
	let stepVal = $derived(field.step ?? (isInt ? 1 : 0.1));
	let hasRange = $derived(field.min !== undefined && field.max !== undefined);
	let numValue = $derived<number | null>(
		typeof currentValue === 'number' && Number.isFinite(currentValue)
			? currentValue
			: currentValue === null || currentValue === undefined || currentValue === ''
				? null
				: Number.isFinite(Number(currentValue))
					? Number(currentValue)
					: null,
	);
	let rangeValue = $derived<number>(numValue !== null ? numValue : (field.min ?? 0));

	function handleNumberInput(raw: string) {
		const trimmed = raw.trim();
		if (trimmed === '') {
			if (field.nullable) {
				onUpdate(field.path, null, 'debounced');
			}
			return;
		}
		const parsed = isInt ? Math.round(Number(trimmed)) : Number(trimmed);
		if (!Number.isFinite(parsed)) return;
		onUpdate(field.path, parsed, 'debounced');
	}

	function commitNormalizedNumber(input: HTMLInputElement, mode: ParamUpdateMode, forceImmediate = false) {
		const trimmed = input.value.trim();
		if (trimmed === '') {
			if (input.validity && !input.validity.valid) {
				input.value = numValue === null ? '' : String(numValue);
				return;
			}
			if (field.nullable) {
				if (numValue !== null || forceImmediate) {
					onUpdate(field.path, null, mode);
				}
				input.value = '';
			} else {
				input.value = numValue === null ? '' : String(numValue);
			}
			return;
		}
		let parsed = isInt ? Math.round(Number(trimmed)) : Number(trimmed);
		if (!Number.isFinite(parsed)) {
			input.value = numValue === null ? '' : String(numValue);
			return;
		}
		if (field.min !== undefined && Number.isFinite(field.min)) {
			parsed = Math.max(field.min, parsed);
		}
		if (field.max !== undefined && Number.isFinite(field.max)) {
			parsed = Math.min(field.max, parsed);
		}
		input.value = String(parsed);
		if (parsed !== numValue || forceImmediate) {
			onUpdate(field.path, parsed, mode);
		}
	}

	function handleStep(direction: -1 | 1) {
		const next = stepNumber(numValue, direction, stepVal, isInt, field.min, field.max);
		onUpdate(field.path, next, 'debounced');
	}

	let rangePointerDown = false;
	let rangeDragged = false;
	let rangeStartValue: number | null = null;

	function parseNumericValue(raw: string): number | null {
		const parsed = isInt ? Math.round(Number(raw)) : Number(raw);
		return Number.isFinite(parsed) ? parsed : null;
	}

	function handleRangePointerDown() {
		rangePointerDown = true;
		rangeDragged = false;
		rangeStartValue = numValue;
	}

	function handleRangeKeyDown() {
		rangePointerDown = false;
		rangeDragged = false;
	}

	function handleRangeInput(raw: string) {
		const parsed = parseNumericValue(raw);
		if (parsed === null) return;
		if (rangePointerDown) {
			// Live-update UI readout and conditional fields while dragging, deferring CAD rebuild to release.
			rangeDragged = true;
			onUpdate(field.path, parsed, 'preview');
		} else {
			onUpdate(field.path, parsed, 'debounced');
		}
	}

	function handleRangeChange(raw: string) {
		const parsed = parseNumericValue(raw);
		const wasPointer = rangePointerDown || rangeDragged;
		rangePointerDown = false;
		rangeDragged = false;
		if (parsed === null) return;
		if (wasPointer) {
			onUpdate(field.path, parsed, 'immediate');
		}
	}

	function handleRangePointerUp(raw: string) {
		rangePointerDown = false;
		if (rangeDragged) {
			const parsed = parseNumericValue(raw);
			if (parsed !== null && parsed === rangeStartValue) {
				// Dragged away and returned to the original value: browser will not fire `change`.
				rangeDragged = false;
				onPreviewCommit?.();
			}
		}
	}

	function handleRangeCancel(raw: string) {
		const hadDrag = rangeDragged;
		rangePointerDown = false;
		rangeDragged = false;
		if (hadDrag) {
			const parsed = parseNumericValue(raw);
			if (parsed !== null) {
				onUpdate(field.path, parsed, 'immediate');
			} else {
				onPreviewCommit?.();
			}
		}
	}

	function handleClearNullable() {
		onUpdate(field.path, null, 'immediate');
	}

	function handleToggleGroupChange(checked: boolean) {
		if (toggleChild) {
			detailsOpen = checked;
			lastToggleState = checked;
			onUpdate(toggleChild.path, checked, 'immediate');
			return;
		}
		if (isNullableGroup) {
			detailsOpen = checked;
			lastToggleState = checked;
			onToggleNullableGroup?.(field.path, field, checked);
		}
	}

	function handleResetField() {
		onUpdate(field.path, deepClone(presetDefaultValue), 'immediate');
	}

	function handleResetToggle(e: MouseEvent) {
		e.preventDefault();
		e.stopPropagation();
		handleToggleGroupChange(toggleDefaultValue);
	}
</script>

{#snippet resetIconButton(actionLabel: string, onReset: (e: MouseEvent) => void)}
	<button
		type="button"
		class="inline-flex shrink-0 cursor-pointer items-center justify-center rounded-full p-0.5 text-primary transition-colors hover:bg-primary/15 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary"
		title={actionLabel}
		aria-label={actionLabel}
		onclick={onReset}
	>
		<svg
			xmlns="http://www.w3.org/2000/svg"
			class="h-3 w-3"
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2.2"
			stroke-linecap="round"
			stroke-linejoin="round"
			aria-hidden="true"
		>
			<path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8" />
			<path d="M3 3v5h5" />
		</svg>
	</button>
{/snippet}

{#snippet componentLinkButton()}
	<button
		type="button"
		class="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded px-1 py-0.5 text-[10px] font-medium transition-colors {isSpecLink
			? 'text-accent/90 hover:bg-accent/10 hover:text-accent'
			: 'text-secondary/90 hover:bg-secondary/10 hover:text-secondary'}"
		title={componentActionTitle}
		aria-label={componentActionTitle}
		onclick={() => onOpenComponent?.(componentId)}
	>
		{#if isSpecLink}
			<svg
				xmlns="http://www.w3.org/2000/svg"
				class="h-2.5 w-2.5 shrink-0"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="2"
				stroke-linecap="round"
				stroke-linejoin="round"
				aria-hidden="true"
			>
				<line x1="4" x2="20" y1="6" y2="6" />
				<line x1="4" x2="20" y1="12" y2="12" />
				<line x1="4" x2="20" y1="18" y2="18" />
				<circle cx="9" cy="6" r="2" />
				<circle cx="15" cy="12" r="2" />
				<circle cx="10" cy="18" r="2" />
			</svg>
		{:else}
			<svg
				xmlns="http://www.w3.org/2000/svg"
				class="h-2.5 w-2.5 shrink-0"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="2"
				stroke-linecap="round"
				stroke-linejoin="round"
				aria-hidden="true"
			>
				<path d="M5.5 8.5 9 12l-3.5 3.5L2 12l3.5-3.5Z" />
				<path d="m12 2 3.5 3.5L12 9 8.5 5.5 12 2Z" />
				<path d="M18.5 8.5 22 12l-3.5 3.5L15 12l3.5-3.5Z" />
				<path d="m12 15 3.5 3.5L12 22l-3.5-3.5L12 15Z" />
			</svg>
		{/if}
		<span class="max-w-28 truncate">{componentExternalLibrary || linkKindLabel}</span>
	</button>
{/snippet}

{#snippet componentPresetControls()}
	{#if componentBundle}
		{#if isSpecLink && componentBundle.presets.length <= 1 && !isMissingComponentPreset}
			{@const singlePreset = componentBundle.presets[0] ?? null}
			<div class="flex min-w-0 items-center justify-between gap-2">
				<span
					class="truncate text-xs font-medium opacity-85"
					title={singlePreset?.description || singlePreset?.label || 'Default'}
				>
					{singlePreset?.label ?? 'Default'}
				</span>
				{#if onOpenComponent}
					<button
						type="button"
						class="shrink-0 cursor-pointer text-[11px] text-primary hover:underline"
						onclick={() => onOpenComponent(componentId)}
					>
						Add presets…
					</button>
				{/if}
			</div>
		{:else}
			<div class="flex min-w-0 items-center gap-1.5">
				<span class="shrink-0 text-[11px] font-medium opacity-75" aria-hidden="true"> Preset </span>
				<div class="min-w-0 flex-1">
					<PresetPicker
						presets={componentBundle.presets}
						selectedKey={activeComponentPresetKey}
						defaultKey={field.component_preset ?? 'default'}
						modified={isComponentGroupOverridden}
						label="{field.label} preset"
						fallbackText={isMissingComponentPreset ? `${activeComponentPresetKey} (missing)` : 'Default'}
						hideBaseBadge={isSpecLink}
						compactTrigger={isSpecLink}
						onSelect={(key) => onSelectComponentPreset?.(field.path, componentId, key)}
					/>
				</div>
				{#if isComponentGroupOverridden}
					{@render resetIconButton(
						`Reset ${field.label} overrides to ${activeComponentPreset?.label ?? 'Base'}`,
						() => onResetComponentGroup?.(field.path, componentId),
					)}
				{:else if isComponentPresetRefModified}
					{@render resetIconButton(
						`Reset ${field.label} preset to ${componentBundle.presets.find((p) => p.key === savedComponentPresetKey)?.label ?? savedComponentPresetKey}`,
						() => onSelectComponentPreset?.(field.path, componentId, savedComponentPresetKey),
					)}
				{/if}
			</div>
		{/if}
		{#if isMissingComponentPreset}
			<div class="flex items-center gap-1 text-[11px] text-warning">
				<span>Preset "{activeComponentPresetKey}" not found — using defaults.</span>
			</div>
		{/if}
		{#if componentBundle.presets_error}
			<div class="text-[11px] break-words text-warning">
				{componentBundle.presets_error}
			</div>
		{/if}
	{/if}
{/snippet}

{#if isVisible}
	{#if field.type === 'group'}
		{#if bodyChildren.length === 0 && !componentBundle && !isToggleableGroup}
			{#if componentId}
				<div class="min-w-0 space-y-2 rounded-box border border-base-300 bg-base-200/60 p-3">
					<div class="flex min-w-0 items-center justify-between gap-2">
						<div class="min-w-0 flex-1">
							<div class="flex min-w-0 items-center gap-1.5">
								<span class="text-xs leading-tight font-semibold break-words">{field.label}</span>
								{#if onOpenComponent}
									{@render componentLinkButton()}
								{/if}
							</div>
							{#if field.description}
								<div class="mt-0.5 text-[11px] leading-snug font-normal break-words opacity-60">
									{field.description}
								</div>
							{/if}
						</div>
					</div>
					{#if hiddenValueEntries.length > 0}
						<div class="border-t border-base-300/50 pt-1">
							<button
								type="button"
								class="inline-flex cursor-pointer items-center gap-1 text-[11px] opacity-65 transition-opacity hover:opacity-100"
								aria-expanded={valuesPeekOpen}
								onclick={() => (valuesPeekOpen = !valuesPeekOpen)}
							>
								<svg
									xmlns="http://www.w3.org/2000/svg"
									class="h-3 w-3 shrink-0 transition-transform duration-150 motion-reduce:transition-none {valuesPeekOpen
										? 'rotate-0'
										: '-rotate-90'}"
									viewBox="0 0 24 24"
									fill="none"
									stroke="currentColor"
									stroke-width="2.2"
									stroke-linecap="round"
									stroke-linejoin="round"
									aria-hidden="true"
								>
									<path d="m6 9 6 6 6-6" />
								</svg>
								<span>Values ({hiddenValueEntries.length})</span>
							</button>
							{#if valuesPeekOpen}
								<dl class="mt-1.5 space-y-1 text-[11px]">
									{#each hiddenValueEntries as entry (entry.path)}
										<div class="flex min-w-0 items-baseline justify-between gap-2">
											<dt class="truncate opacity-65">{entry.label}</dt>
											<dd class="shrink-0 font-mono opacity-90">{entry.value}</dd>
										</div>
									{/each}
								</dl>
							{/if}
						</div>
					{/if}
				</div>
			{/if}
		{:else if bodyChildren.length === 0 && !componentBundle && isToggleableGroup}
			<div class="min-w-0 rounded-box border border-base-300 bg-base-200/60 px-3 py-2">
				<div class="flex min-w-0 items-center justify-between gap-2">
					<div class="min-w-0 flex-1">
						<div class="flex min-w-0 items-center gap-1.5">
							<span class="text-xs leading-tight font-semibold break-words">{field.label}</span>
							{#if componentId && onOpenComponent}
								{@render componentLinkButton()}
							{/if}
						</div>
						{#if field.description}
							<div class="mt-0.5 text-[11px] leading-snug font-normal break-words opacity-60">
								{field.description}
							</div>
						{/if}
					</div>
					<span class="flex shrink-0 items-center gap-1.5">
						{#if isToggleModified}
							{@render resetIconButton(toggleResetActionLabel, handleResetToggle)}
						{/if}
						<input
							type="checkbox"
							class="toggle toggle-primary toggle-xs"
							aria-label="Enable {field.label}"
							checked={toggleChecked}
							onchange={(e) => handleToggleGroupChange((e.currentTarget as HTMLInputElement).checked)}
						/>
					</span>
				</div>
			</div>
		{:else if bodyChildren.length === 0 && componentId && componentBundle && !isToggleableGroup}
			<div class="min-w-0 space-y-2 rounded-box border border-base-300 bg-base-200/60 p-3">
				<div class="flex min-w-0 items-center justify-between gap-2">
					<div class="min-w-0 flex-1">
						<div class="flex min-w-0 items-center gap-1.5">
							<span class="text-xs leading-tight font-semibold break-words">{field.label}</span>
							{#if onOpenComponent}
								{@render componentLinkButton()}
							{/if}
						</div>
						{#if field.description}
							<div class="mt-0.5 text-[11px] leading-snug font-normal break-words opacity-60">
								{field.description}
							</div>
						{/if}
					</div>
				</div>
				<div class="space-y-1.5 border-t border-base-300/60 pt-1.5">
					{@render componentPresetControls()}
				</div>
				{#if hiddenValueEntries.length > 0}
					<div class="border-t border-base-300/50 pt-1">
						<button
							type="button"
							class="inline-flex cursor-pointer items-center gap-1 text-[11px] opacity-65 transition-opacity hover:opacity-100"
							aria-expanded={valuesPeekOpen}
							onclick={() => (valuesPeekOpen = !valuesPeekOpen)}
						>
							<svg
								xmlns="http://www.w3.org/2000/svg"
								class="h-3 w-3 shrink-0 transition-transform duration-150 motion-reduce:transition-none {valuesPeekOpen
									? 'rotate-0'
									: '-rotate-90'}"
								viewBox="0 0 24 24"
								fill="none"
								stroke="currentColor"
								stroke-width="2.2"
								stroke-linecap="round"
								stroke-linejoin="round"
								aria-hidden="true"
							>
								<path d="m6 9 6 6 6-6" />
							</svg>
							<span>Values ({hiddenValueEntries.length})</span>
						</button>
						{#if valuesPeekOpen}
							<dl class="mt-1.5 space-y-1 text-[11px]">
								{#each hiddenValueEntries as entry (entry.path)}
									<div class="flex min-w-0 items-baseline justify-between gap-2">
										<dt class="truncate opacity-65">{entry.label}</dt>
										<dd class="shrink-0 font-mono opacity-90">{entry.value}</dd>
									</div>
								{/each}
							</dl>
						{/if}
					</div>
				{/if}
			</div>
		{:else}
			<details
				class="collapse-arrow collapse min-w-0 rounded-box border border-base-300 bg-base-200/60"
				bind:open={detailsOpen}
			>
				<summary class="collapse-title min-h-0 min-w-0 py-2 pr-9 pl-3">
					<!-- Inner flex wrapper because DaisyUI v5 sets display: block on details > summary -->
					<div class="flex min-w-0 items-center justify-between gap-2">
						<div class="min-w-0 flex-1">
							<div class="flex min-w-0 items-center gap-1.5">
								<span class="text-xs leading-tight font-semibold break-words">{field.label}</span>
								{#if componentId && onOpenComponent}
									<!-- svelte-ignore a11y_click_events_have_key_events -->
									<!-- svelte-ignore a11y_no_static_element_interactions -->
									<span
										class="inline-flex shrink-0 items-center"
										onclick={(e) => e.stopPropagation()}
									>
										{@render componentLinkButton()}
									</span>
								{/if}
							</div>
							{#if field.description}
								<div class="mt-0.5 text-[11px] leading-snug font-normal break-words opacity-60">
									{field.description}
								</div>
							{/if}
						</div>
						{#if isToggleableGroup}
							<!-- svelte-ignore a11y_click_events_have_key_events -->
							<!-- svelte-ignore a11y_no_static_element_interactions -->
							<span class="flex shrink-0 items-center gap-1.5" onclick={(e) => e.stopPropagation()}>
								{#if isToggleModified}
									{@render resetIconButton(toggleResetActionLabel, handleResetToggle)}
								{/if}
								<input
									type="checkbox"
									class="toggle toggle-primary toggle-xs"
									aria-label="Enable {field.label}"
									checked={toggleChecked}
									onchange={(e) =>
										handleToggleGroupChange((e.currentTarget as HTMLInputElement).checked)}
								/>
							</span>
						{/if}
					</div>
				</summary>
				{#if bodyChildren.length > 0 || componentBundle}
					<div class="collapse-content min-w-0 px-3 pt-1 pb-3">
						<div
							class="min-w-0 space-y-2.5 border-t border-base-300/70 pt-2 transition-opacity"
							class:opacity-45={isToggleableGroup && !toggleChecked}
							inert={isToggleableGroup && !toggleChecked}
						>
							{#if componentId && componentBundle}
								<div
									class="space-y-1.5 {bodyChildren.length > 0
										? 'border-b border-base-300/60 pb-2'
										: ''}"
								>
									{@render componentPresetControls()}
								</div>
							{/if}

							{#each bodyChildren as child (child.path)}
								<Self
									field={child}
									{rootParams}
									groupParams={childGroupParams}
									presetDefaults={childPresetDefaults}
									{components}
									{externalComponentLibraries}
									{selectedComponentPresets}
									{presetComponentPresets}
									{onUpdate}
									{onPreviewCommit}
									{onToggleNullableGroup}
									{onSelectComponentPreset}
									{onResetComponentGroup}
									{onOpenComponent}
								/>
							{/each}
						</div>
					</div>
				{/if}
			</details>
		{/if}
	{:else if field.type === 'list' && field.item}
		<ParamListField {field} {rootParams} {groupParams} {presetDefaults} {onUpdate} {onPreviewCommit} />
	{:else if field.type === 'bool' && field.nullable}
		<div class="w-full min-w-0 py-0.5">
			<div
				class="flex min-w-0 flex-col justify-between gap-1.5 @[240px]:flex-row @[240px]:items-center @[240px]:gap-2"
			>
				<div class="flex min-w-0 flex-1 items-center gap-1">
					<span class="min-w-0 text-xs leading-snug font-medium break-words">{field.label}</span>
					{#if field.description}
						<InfoTooltip text={field.description} label={field.label} />
					{/if}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<div class="join shrink-0 self-end @[240px]:self-auto" role="group" aria-label={field.label}>
					<button
						type="button"
						class="btn join-item px-1.5 btn-xs"
						class:btn-primary={currentValue === null || currentValue === undefined}
						class:btn-ghost={currentValue !== null && currentValue !== undefined}
						class:border-base-300={currentValue !== null && currentValue !== undefined}
						onclick={() => onUpdate(field.path, null, 'immediate')}
					>
						Auto
					</button>
					<button
						type="button"
						class="btn join-item px-1.5 btn-xs"
						class:btn-primary={currentValue === true}
						class:btn-ghost={currentValue !== true}
						class:border-base-300={currentValue !== true}
						onclick={() => onUpdate(field.path, true, 'immediate')}
					>
						On
					</button>
					<button
						type="button"
						class="btn join-item px-1.5 btn-xs"
						class:btn-primary={currentValue === false}
						class:btn-ghost={currentValue !== false}
						class:border-base-300={currentValue !== false}
						onclick={() => onUpdate(field.path, false, 'immediate')}
					>
						Off
					</button>
				</div>
			</div>
		</div>
	{:else if field.type === 'bool'}
		<div class="w-full min-w-0 py-0.5">
			<div class="flex min-w-0 items-center justify-between gap-2">
				<div class="flex min-w-0 flex-1 items-center gap-1">
					<label
						for="param-{field.path}"
						class="min-w-0 cursor-pointer text-xs leading-snug font-medium break-words"
					>
						{field.label}
					</label>
					{#if field.description}
						<InfoTooltip text={field.description} label={field.label} />
					{/if}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<input
					id="param-{field.path}"
					type="checkbox"
					class="toggle shrink-0 toggle-primary toggle-xs"
					checked={Boolean(currentValue)}
					onchange={(e) => onUpdate(field.path, (e.currentTarget as HTMLInputElement).checked, 'immediate')}
				/>
			</div>
		</div>
	{:else if field.type === 'enum'}
		<div class="w-full min-w-0">
			<div class="flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1">
				<div class="flex max-w-full min-w-0 flex-auto items-center gap-1">
					<label class="min-w-0 text-xs leading-snug font-medium break-words" for="param-{field.path}">
						{field.label}
					</label>
					{#if field.description}
						<InfoTooltip text={field.description} label={field.label} />
					{/if}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<select
					id="param-{field.path}"
					class="select-bordered param-select select select-xs"
					value={currentValue === null || currentValue === undefined ? '' : String(currentValue)}
					onchange={(e) => {
						const v = (e.currentTarget as HTMLSelectElement).value;
						onUpdate(field.path, field.nullable && v === '' ? null : v, 'immediate');
					}}
				>
					{#if field.nullable}
						<option value="">Auto</option>
					{/if}
					{#each field.choices ?? [] as choice (choice)}
						<option value={choice}>{choice}</option>
					{/each}
				</select>
			</div>
		</div>
	{:else if field.type === 'int' || field.type === 'float'}
		<div class="w-full min-w-0">
			<div
				class="flex min-w-0 flex-col justify-between gap-1 @[240px]:flex-row @[240px]:items-center @[240px]:gap-2"
			>
				<div class="flex min-w-0 flex-1 items-center gap-1">
					<label class="min-w-0 text-xs leading-snug font-medium break-words" for="param-{field.path}">
						{field.label}{#if field.unit}<span class="ml-1 font-normal opacity-55">
								({field.unit})
							</span>{/if}
					</label>
					{#if field.description}
						<InfoTooltip text={field.description} label={field.label} />
					{/if}
					{#if isModified}
						{@render resetIconButton(resetActionLabel, handleResetField)}
					{/if}
				</div>
				<div class="flex shrink-0 items-center gap-1 self-end @[240px]:self-auto">
					{#if field.nullable && numValue !== null}
						<button
							type="button"
							class="btn h-(--param-control-height) min-h-0 w-5 btn-ghost px-0 text-xs opacity-60 btn-xs hover:opacity-100"
							title="Reset to Auto"
							aria-label="Reset {field.label} to Auto"
							onclick={handleClearNullable}
						>
							×
						</button>
					{/if}
					<div class="join w-28 items-center">
						<button
							type="button"
							class="btn join-item h-(--param-control-height) min-h-0 w-6 shrink-0 border border-base-300 btn-ghost px-0 font-mono text-xs leading-none btn-xs"
							aria-label="Decrease {field.label}"
							onclick={() => handleStep(-1)}
						>
							−
						</button>
						<input
							id="param-{field.path}"
							type="number"
							value={numValue === null ? '' : String(numValue)}
							placeholder={field.nullable ? 'Auto' : ''}
							step={stepVal}
							min={field.min}
							max={field.max}
							class="input-bordered no-spinner input join-item h-(--param-control-height) min-w-0 flex-1 px-1.5 text-center font-mono text-xs input-xs"
							oninput={(e) => handleNumberInput((e.currentTarget as HTMLInputElement).value)}
							onblur={(e) => commitNormalizedNumber(e.currentTarget as HTMLInputElement, 'immediate')}
							onkeydown={(e) => {
								if (e.key === 'Enter') {
									e.preventDefault();
									const el = e.currentTarget as HTMLInputElement;
									commitNormalizedNumber(el, 'immediate', true);
									el.blur();
								}
							}}
						/>
						<button
							type="button"
							class="btn join-item h-(--param-control-height) min-h-0 w-6 shrink-0 border border-base-300 btn-ghost px-0 font-mono text-xs leading-none btn-xs"
							aria-label="Increase {field.label}"
							onclick={() => handleStep(1)}
						>
							+
						</button>
					</div>
				</div>
			</div>
			{#if hasRange}
				<input
					type="range"
					min={field.min}
					max={field.max}
					step={stepVal}
					value={rangeValue}
					class="param-range range mt-1 w-full range-primary range-xs"
					class:opacity-40={field.nullable && numValue === null}
					onpointerdown={handleRangePointerDown}
					onkeydown={handleRangeKeyDown}
					oninput={(e) => handleRangeInput((e.currentTarget as HTMLInputElement).value)}
					onchange={(e) => handleRangeChange((e.currentTarget as HTMLInputElement).value)}
					onpointerup={(e) => handleRangePointerUp((e.currentTarget as HTMLInputElement).value)}
					onpointercancel={(e) => handleRangeCancel((e.currentTarget as HTMLInputElement).value)}
					onblur={(e) => handleRangeCancel((e.currentTarget as HTMLInputElement).value)}
				/>
			{/if}
		</div>
	{:else}
		<div class="w-full min-w-0">
			<div class="mb-1 flex min-w-0 items-center gap-1">
				<label class="min-w-0 text-xs leading-snug font-medium break-words" for="param-{field.path}">
					{field.label}
				</label>
				{#if field.description}
					<InfoTooltip text={field.description} label={field.label} />
				{/if}
				{#if isModified}
					{@render resetIconButton(resetActionLabel, handleResetField)}
				{/if}
			</div>
			<input
				id="param-{field.path}"
				type="text"
				value={currentValue === null || currentValue === undefined
					? ''
					: typeof currentValue === 'object'
						? JSON.stringify(currentValue)
						: String(currentValue)}
				placeholder={field.nullable ? 'Auto' : ''}
				class="input-bordered input w-full input-xs"
				oninput={(e) => {
					const v = (e.currentTarget as HTMLInputElement).value;
					onUpdate(field.path, field.nullable && v === '' ? null : v, 'debounced');
				}}
			/>
		</div>
	{/if}
{/if}
