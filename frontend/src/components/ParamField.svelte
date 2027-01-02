<script module lang="ts">
	import type { DynamicState } from '../lib/dynamic';
	import type { ReadmeLink } from '../lib/readmeParameters';
	import type {
		ComponentPresetBundle,
		ParamField,
		ParamsRecord,
		ParamUpdateMode,
		VariableEntry,
		CreateAndLinkVariable,
	} from '../lib/types';

	export interface ParamFieldProps {
		field: ParamField;
		/** For a group: draw it as a section of the pane rather than a card. */
		section?: boolean;
		/** Inside a standalone spec editor, unset fields mean "Not set" (not "Auto") and required fields are marked. */
		inSpec?: boolean;
		/** Inside a list item: list items do not support variable links. */
		inList?: boolean;
		rootParams: ParamsRecord;
		groupParams: ParamsRecord;
		presetDefaults: ParamsRecord;
		components?: Record<string, ComponentPresetBundle>;
		externalComponentLibraries?: Record<string, string>;
		selectedComponentPresets?: Record<string, string>;
		presetComponentPresets?: Record<string, string>;
		/** Live variable links for the active model, by dotted field path. */
		paramLinks?: Record<string, string>;
		/** Variable links saved in the selected preset, by dotted field path. */
		presetLinks?: Record<string, string>;
		/** Paths driven by `bind=`, which cannot be linked to user variables. */
		boundFieldPaths?: ReadonlySet<string>;
		/** Validation errors on currently linked fields, by dotted field path. */
		liveLinkErrors?: Record<string, string>;
		/** Available variables for linking. */
		variables?: readonly VariableEntry[];
		variableOverride?: (link: string) => VariableEntry | undefined;
		/** What the model's functions said about each field, by path: limits, visibility, fitting presets. */
		dynamicState?: DynamicState;
		onUpdate: (path: string, value: unknown, mode?: ParamUpdateMode) => void;
		onResetField?: (path: string, value: unknown, link?: string) => void;
		onLinkVariable?: (path: string, varName: string) => string | null | void;
		onUnlinkVariable?: (path: string) => void;
		onCreateAndLinkVariable?: CreateAndLinkVariable;
		onOpenVariables?: (focusName?: string) => void;
		onRebuild?: () => void;
		onPreviewCommit?: () => void;
		onToggleNullableGroup?: (path: string, field: ParamField, enabled: boolean) => void;
		onSelectComponentPreset?: (path: string, presetKey: string) => void;
		onResetComponentGroup?: (path: string) => void;
		onOpenComponent?: (componentId: string) => void;
		/** Where a README explains each field, by field path. */
		readmeLinks?: Record<string, ReadmeLink>;
		onOpenReadme?: (link: ReadmeLink) => void;
		/** The paths of the fields that a search found, which are the only ones to show. Null without one. */
		matches?: ReadonlySet<string> | null;
	}
</script>

<script lang="ts">
	import { describedByIds } from '../lib/describedBy';
	import { dynamicErrorNotices, effectiveBounds, effectiveCallout, isFieldShown, limitNotice } from '../lib/dynamic';
	import { deepClone, paramsEqual } from '../lib/params';
	import { describeParamValue, fieldValue } from '../lib/paramValues';
	import { isLinkableField } from '../lib/variables';
	import ParamCallout from './ParamCallout.svelte';
	import ParamGroupField from './ParamGroupField.svelte';
	import ParamLabel from './ParamLabel.svelte';
	import ParamListField from './ParamListField.svelte';
	import ParamNumberField from './ParamNumberField.svelte';
	import ParamReadmeLink from './ParamReadmeLink.svelte';
	import ResetButton from './ResetButton.svelte';

	/** One parameter of a model, with the control for its type. Groups, lists and numbers have their own components. */
	let props: ParamFieldProps = $props();
	let {
		field,
		inSpec = false,
		inList = false,
		rootParams,
		groupParams,
		presetDefaults,
		paramLinks = {},
		presetLinks = {},
		boundFieldPaths,
		liveLinkErrors = {},
		variables = [],
		variableOverride,
		dynamicState = {},
		onUpdate,
		onResetField,
		onLinkVariable,
		onUnlinkVariable,
		onCreateAndLinkVariable,
		onOpenVariables,
		onRebuild,
		onPreviewCommit,
		readmeLinks = {},
		onOpenReadme,
		matches = null,
	} = $derived(props);

	let controlId = $derived(`param-${field.path}`);
	let descriptionId = $derived(`param-${field.path}-description`);
	let fieldDynamic = $derived(dynamicState[field.path]);
	let callout = $derived(effectiveCallout(field, fieldDynamic));
	let calloutId = $derived(callout ? `param-${field.path}-callout` : undefined);
	let describedBy = $derived(describedByIds(field.description && descriptionId, calloutId));
	let isVisible = $derived(
		(matches?.has(field.path) ?? true) && isFieldShown(field, fieldDynamic, rootParams, groupParams),
	);
	/** What no value is called. */
	let nullLabel = $derived(inSpec ? 'Not set' : 'Auto');
	let placeholder = $derived(field.nullable ? nullLabel : inSpec ? 'Required' : '');

	/** Null when it is not set. */
	let value = $derived(fieldValue(field, rootParams) ?? null);
	let presetValue = $derived(fieldValue(field, presetDefaults));
	let linkedVar = $derived(paramLinks[field.path]);
	let presetLinkedVar = $derived(presetLinks[field.path]);
	let linkError = $derived(liveLinkErrors[field.path]);
	let linkable = $derived(isLinkableField(field, { inSpec, inList, boundPaths: boundFieldPaths }));
	let isModified = $derived(
		(presetValue !== undefined
			? !paramsEqual(fieldValue(field, rootParams), presetValue)
			: Boolean(field.nullable) && value !== null) || linkedVar !== presetLinkedVar,
	);
	let resetTargetLabel = $derived(
		presetLinkedVar
			? `=${presetLinkedVar} (${describeParamValue(presetValue, field, nullLabel)})`
			: describeParamValue(presetValue, field, nullLabel),
	);

	function handleReset() {
		const targetValue = presetValue === undefined ? (field.nullable ? null : undefined) : deepClone(presetValue);
		if (onResetField) onResetField(field.path, targetValue, presetLinkedVar);
		else if (targetValue !== undefined) onUpdate(field.path, targetValue, 'immediate');
	}

	let number = $derived(field.type === 'int' || field.type === 'float' ? toNumber(value) : null);
	// Values are never rewritten: one typed past a limit is kept with a notice, and the slider and
	// stepper widen the limits to include it.
	let bounds = $derived(effectiveBounds(field, fieldDynamic));
	let notice = $derived(limitNotice(field, bounds, number));

	function toNumber(raw: unknown): number | null {
		if (raw === null || raw === '') return null;
		const parsed = Number(raw);
		return Number.isFinite(parsed) ? parsed : null;
	}
</script>

{#snippet readmeLink()}
	<ParamReadmeLink link={readmeLinks[field.path]} label={field.label} onOpen={onOpenReadme} />
{/snippet}

<!-- The name, and what follows it. `labelFor` is the control it names, when it is a single one. -->
{#snippet heading(labelFor?: string)}
	<ParamLabel label={field.label} unit={field.unit} description={field.description} {descriptionId} for={labelFor} />
	{@render readmeLink()}
	{#if isModified}
		<ResetButton label="Reset {field.label} to {resetTargetLabel}" onclick={handleReset} />
	{/if}
{/snippet}

{#snippet numberHeading()}
	{@render heading(controlId)}
{/snippet}

<!-- What the model says about this field: its callout, a limit its value is past, or a function that failed. -->
{#snippet notices()}
	{#if callout}
		<ParamCallout {callout} id={calloutId} />
	{/if}
	{#if notice}
		<div class="hint hint--warning">{notice}</div>
	{/if}
	{#each dynamicErrorNotices(fieldDynamic) as message (message)}
		<div class="hint hint--warning break-words">{message}</div>
	{/each}
{/snippet}

{#if field.type === 'group'}
	<ParamGroupField {...props} shown={isVisible} />
{:else if isVisible}
	<!-- One element, so that a group's gap between fields never parts a control from its notices. -->
	<div class="w-full min-w-0">
		{#if field.type === 'list' && field.item}
			<ParamListField
				{field}
				{rootParams}
				{groupParams}
				{presetDefaults}
				{onUpdate}
				{onPreviewCommit}
				{readmeLink}
				{calloutId}
			/>
		{:else if field.type === 'int' || field.type === 'float'}
			<ParamNumberField
				{field}
				value={number}
				{bounds}
				{placeholder}
				{describedBy}
				{inSpec}
				{linkable}
				{linkedVar}
				overridden={linkedVar ? variableOverride?.(linkedVar) : undefined}
				{linkError}
				{variables}
				heading={numberHeading}
				{onUpdate}
				{onLinkVariable}
				{onUnlinkVariable}
				{onCreateAndLinkVariable}
				{onOpenVariables}
				{onRebuild}
				{onPreviewCommit}
			/>
		{:else if field.type === 'bool' && field.nullable}
			<div class="py-0.5">
				<div
					class="flex min-w-0 flex-col justify-between gap-1.5 @[240px]:flex-row @[240px]:items-center @[240px]:gap-2"
				>
					<div class="flex min-w-0 flex-1 items-center gap-1">
						{@render heading()}
					</div>
					<div
						class="join shrink-0 self-end @[240px]:self-auto"
						role="group"
						aria-label={field.label}
						aria-describedby={describedBy}
					>
						{#each [{ label: nullLabel, choice: null }, { label: 'On', choice: true }, { label: 'Off', choice: false }] as { label, choice } (choice)}
							<button
								type="button"
								class="btn join-item px-1.5 btn-xs {value === choice
									? 'btn-primary'
									: 'border-(--field-border-color) btn-ghost'}"
								onclick={() => onUpdate(field.path, choice, 'immediate')}
							>
								{label}
							</button>
						{/each}
					</div>
				</div>
			</div>
		{:else if field.type === 'bool'}
			<div class="py-0.5">
				<div class="flex min-w-0 items-center justify-between gap-2">
					<div class="flex min-w-0 flex-1 items-center gap-1">
						{@render heading(controlId)}
					</div>
					<input
						id={controlId}
						aria-describedby={describedBy}
						type="checkbox"
						class="toggle shrink-0 toggle-primary toggle-xs"
						checked={Boolean(value)}
						onchange={(e) => onUpdate(field.path, e.currentTarget.checked, 'immediate')}
					/>
				</div>
			</div>
		{:else if field.type === 'enum'}
			<div class="flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1">
				<div class="flex max-w-full min-w-0 flex-auto items-center gap-1">
					{@render heading(controlId)}
				</div>
				<select
					id={controlId}
					aria-describedby={describedBy}
					class="select-bordered param-select select select-xs"
					value={value === null ? '' : String(value)}
					onchange={(e) => {
						const picked = e.currentTarget.value;
						onUpdate(field.path, field.nullable && picked === '' ? null : picked, 'immediate');
					}}
				>
					{#if field.nullable}
						<option value="">{nullLabel}</option>
					{/if}
					{#each field.choices ?? [] as choice (choice)}
						<option value={choice}>{choice}</option>
					{/each}
				</select>
			</div>
		{:else}
			<div class="mb-1 flex min-w-0 items-center gap-1">
				{@render heading(controlId)}
			</div>
			<input
				id={controlId}
				aria-describedby={describedBy}
				type="text"
				value={value === null ? '' : typeof value === 'object' ? JSON.stringify(value) : String(value)}
				{placeholder}
				class="input-bordered input w-full input-xs"
				oninput={(e) => {
					const typed = e.currentTarget.value;
					onUpdate(field.path, field.nullable && typed === '' ? null : typed, 'debounced');
				}}
			/>
		{/if}
		{@render notices()}
	</div>
{/if}
