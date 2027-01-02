<script lang="ts">
	import { PRESET_SOURCE_BADGES, STATUS_BADGES } from '../lib/statusBadges';
	import { ACCEPTED_BELOW_TARGET } from '../lib/acceptedContrast';
	import { missingThemeVars } from '../lib/contrastMeasure';
	import { afterPageSettles } from '../lib/pageSettled';
	import { measureGeneration, provideThemeSampleReport } from '../lib/themeSampleReport.svelte';
	import type { BadgeTone } from '../lib/types';
	import { VERIFICATION_STATUSES } from '../lib/verification';
	import Alert from './Alert.svelte';
	import Badge from './Badge.svelte';
	import ContrastSample from './ContrastSample.svelte';
	import FormField from './FormField.svelte';
	import IconButton from './IconButton.svelte';
	import MenuItem from './MenuItem.svelte';
	import NoticeDot from './NoticeDot.svelte';
	import RowActionButton from './RowActionButton.svelte';
	import RowBadge from './RowBadge.svelte';
	import RowIcon from './RowIcon.svelte';
	import RowNotice from './RowNotice.svelte';
	import ThemeSampleSection from './ThemeSampleSection.svelte';
	import ToolbarButton from './ToolbarButton.svelte';
	import VerificationIcon from './VerificationIcon.svelte';
	import LucideChevronRight from '~icons/lucide/chevron-right';
	import LucideComponent from '~icons/lucide/component';
	import LucideFolder from '~icons/lucide/folder';
	import LucideLock from '~icons/lucide/lock';
	import LucideCircleAlert from '~icons/lucide/circle-alert';
	import LucidePlus from '~icons/lucide/plus';
	import LucideSettings from '~icons/lucide/settings';
	import LucideTable2 from '~icons/lucide/table-2';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';

	/**
	 * Every colour role of one theme on the app's real components, with the measured contrast of
	 * each coloured sample. Rendering it inside any container previews a theme without applying it.
	 */
	interface Props {
		theme: string;
		/** The heading; the theme id when omitted. */
		label?: string;
	}

	let { theme, label = theme }: Props = $props();

	// A ThemeSample shows one theme for its whole life, so reading `theme` once is right.
	// svelte-ignore state_referenced_locally
	const report = provideThemeSampleReport(ACCEPTED_BELOW_TARGET[theme]);
	const noop = () => {};

	let root: HTMLElement | undefined = $state();

	// Checked when the ContrastSamples measure: once the page has settled, and on every re-measure.
	$effect(() => {
		measureGeneration();
		const element = root;
		if (!element) return;
		let cancelled = false;
		const frame = requestAnimationFrame(async () => {
			await afterPageSettles();
			if (!cancelled) report.setMissingVars(missingThemeVars(element));
		});
		return () => {
			cancelled = true;
			cancelAnimationFrame(frame);
		};
	});

	const PANES = [
		{ name: 'base-100', class: 'bg-base-100' },
		{ name: 'base-200', class: 'bg-base-200' },
		{ name: 'base-300', class: 'bg-base-300' },
	] as const;
	const TONES = ['error', 'warning', 'info', 'success'] as const;
	const ALERT_VARIANTS = ['primary', 'secondary', 'accent', 'error', 'warning', 'info', 'success'] as const;
	const BADGE_TONES: BadgeTone[] = [
		'base',
		'neutral',
		'primary',
		'secondary',
		'accent',
		'info',
		'success',
		'warning',
		'error',
	];
	/** Tones the compact badge is used with: Base (accent), User (neutral) and Preferred (primary). */
	const COMPACT_BADGE_TONES: BadgeTone[] = ['accent', 'neutral', 'primary'];
	const FILLS = [
		{ name: 'primary', class: 'bg-primary text-primary-content' },
		{ name: 'secondary', class: 'bg-secondary text-secondary-content' },
		{ name: 'accent', class: 'bg-accent text-accent-content' },
		{ name: 'neutral', class: 'bg-neutral text-neutral-content' },
		{ name: 'info', class: 'bg-info text-info-content' },
		{ name: 'success', class: 'bg-success text-success-content' },
		{ name: 'warning', class: 'bg-warning text-warning-content' },
		{ name: 'error', class: 'bg-error text-error-content' },
	] as const;
	const BUTTONS = [
		{ name: 'primary', class: 'btn-primary' },
		{ name: 'secondary', class: 'btn-secondary' },
		{ name: 'accent', class: 'btn-accent' },
		{ name: 'neutral', class: 'btn-neutral' },
		{ name: 'ghost', class: 'btn-ghost' },
		{ name: 'outline', class: 'btn-outline' },
	] as const;
</script>

{#snippet toneText(tone: (typeof TONES)[number], paneName: string)}
	{#if tone === 'error'}
		<ContrastSample label="{paneName} tone-text error" class="tone-text--error text-xs">Error text</ContrastSample>
	{:else if tone === 'warning'}
		<ContrastSample label="{paneName} tone-text warning" class="tone-text--warning text-xs">
			Warning text
		</ContrastSample>
	{:else if tone === 'info'}
		<ContrastSample label="{paneName} tone-text info" class="tone-text--info text-xs">Info text</ContrastSample>
	{:else}
		<ContrastSample label="{paneName} tone-text success" class="tone-text--success text-xs">
			Success text
		</ContrastSample>
	{/if}
{/snippet}

{#snippet pane(paneClass: string, name: string)}
	<div class="theme-sample__pane {paneClass}">
		<div class="theme-sample__pane-name">{name}</div>
		<div class="theme-sample__stack">
			<ContrastSample label="{name} base-content" class="text-xs">Body text</ContrastSample>
			<ContrastSample label="{name} hint" class="hint">Hint: secondary text</ContrastSample>
			<ContrastSample label="{name} path-text" class="path-text">/libraries/demo/model.py</ContrastSample>
			<ContrastSample label="{name} hint--warning" class="hint hint--warning">Hint: a warning</ContrastSample>
			<ContrastSample label="{name} hint--error" class="hint hint--error">Hint: an error</ContrastSample>
			{#each TONES as tone (tone)}
				{@render toneText(tone, name)}
			{/each}
		</div>
		<div class="theme-sample__row">
			<ContrastSample label="{name} text-primary-text" class="text-xs text-primary-text">
				Primary text
			</ContrastSample>
			<ContrastSample label="{name} text-secondary-text" class="text-xs text-secondary-text">
				Secondary text
			</ContrastSample>
			<ContrastSample label="{name} text-accent-text" class="text-xs text-accent-text">
				Accent text
			</ContrastSample>
		</div>
		<div class="theme-sample__row">
			<ContrastSample label="{name} primary icon" kind="icon" class="text-primary-text">
				<LucideFolder class="h-3.5 w-3.5" aria-hidden="true" />
			</ContrastSample>
			<ContrastSample label="{name} secondary icon" kind="icon" class="text-secondary-text">
				<LucideComponent class="h-3.5 w-3.5" aria-hidden="true" />
			</ContrastSample>
			<ContrastSample label="{name} accent icon" kind="icon" class="text-accent-text">
				<LucideTable2 class="h-3.5 w-3.5" aria-hidden="true" />
			</ContrastSample>
		</div>
	</div>
{/snippet}

<div bind:this={root} class="theme-sample bg-base-100 text-base-content" data-theme={theme}>
	<header class="theme-sample__header">
		<h2 class="theme-sample__name">{label}</h2>
		{#if report.missingVars.length > 0}
			<div class="hint hint--error" role="alert">
				Theme variables missing: {report.missingVars.join(', ')}. The styles are out of date, so nothing here
				can be measured. Restart the dev server or reload the page.
			</div>
		{:else if report.failures.length === 0 && report.unmeasured.length === 0 && report.acceptedBelowTarget.length === 0}
			<div class="hint">{report.measured} measured, all at target</div>
		{:else}
			<!-- Collapsed by default so every theme's header is the same height and the sections line up. -->
			<details>
				<summary class="hint disclosure__summary">
					<LucideChevronRight class="disclosure__chevron" aria-hidden="true" />
					<span>
						{report.measured} measured,
						{#if report.failures.length > 0 || report.unmeasured.length > 0}
							<span class="tone-text--error font-semibold">
								{report.failures.length} under target{report.unmeasured.length > 0
									? `, ${report.unmeasured.length} unmeasured`
									: ''}
							</span>
						{:else}
							all at target
						{/if}
						{report.acceptedBelowTarget.length > 0
							? `(${report.acceptedBelowTarget.length} accepted below target)`
							: ''}
					</span>
				</summary>
				<ul class="hint theme-sample__failures">
					{#each report.failures as failure (failure.label)}
						<li>{failure.label} {failure.ratio?.toFixed(2)} &lt; {failure.minimum}</li>
					{/each}
					{#each report.unmeasured as sample (sample.label)}
						<li>{sample.label} unmeasured</li>
					{/each}
					{#each report.acceptedBelowTarget as sample (sample.label)}
						<li class="theme-sample__accepted">
							{sample.label}
							{sample.ratio?.toFixed(2)} &lt; {sample.minimum} (accepted)
						</li>
					{/each}
				</ul>
			</details>
		{/if}
	</header>

	<ThemeSampleSection title="Base panes">
		<div class="theme-sample__panes">
			{#each PANES as p (p.name)}
				{@render pane(p.class, p.name)}
			{/each}
		</div>
	</ThemeSampleSection>

	<ThemeSampleSection title="Fills and their content">
		<div class="theme-sample__row">
			{#each FILLS as fill (fill.name)}
				<ContrastSample label="{fill.name} content on fill" class="theme-sample__fill {fill.class}">
					{fill.name}
				</ContrastSample>
			{/each}
		</div>
	</ThemeSampleSection>

	<ThemeSampleSection title="Alerts">
		<div class="theme-sample__stack">
			{#each ALERT_VARIANTS as variant (variant)}
				<ContrastSample label="soft alert {variant}" inner>
					<Alert {variant} title="Soft {variant}">A soft alert with a title.</Alert>
				</ContrastSample>
			{/each}
			{#each ALERT_VARIANTS as variant (variant)}
				<ContrastSample label="soft alert {variant}, no title" inner>
					<Alert {variant} onDismiss={noop}>Soft {variant}, no title, dismissible.</Alert>
				</ContrastSample>
			{/each}
			{#each ALERT_VARIANTS as variant (variant)}
				<ContrastSample label="solid alert {variant}" inner>
					<Alert {variant} soft={false} title="Solid {variant}" onDismiss={noop}>
						A solid alert with a title.
					</Alert>
				</ContrastSample>
			{/each}
		</div>
	</ThemeSampleSection>

	<ThemeSampleSection title="Badges">
		<div class="theme-sample__stack">
			<!-- Mirrors how the app uses Badge (grep "<Badge"): the house soft style in every tone, the
			     compact size on the preset-picker badges, and the few other variants in use. Keep it in
			     step with real usage rather than showing every combination. -->
			<div class="theme-sample__row">
				{#each BADGE_TONES as tone (tone)}
					<ContrastSample label="badge {tone} soft" inner>
						<Badge {tone}>{tone}</Badge>
					</ContrastSample>
				{/each}
			</div>
			<div class="theme-sample__row">
				{#each COMPACT_BADGE_TONES as tone (tone)}
					<ContrastSample label="badge {tone} compact" inner>
						<Badge {tone} size="compact">{tone}</Badge>
					</ContrastSample>
				{/each}
				<ContrastSample label="badge ghost" inner><Badge variant="ghost">ghost</Badge></ContrastSample>
				<ContrastSample label="badge outline" inner><Badge variant="outline">outline</Badge></ContrastSample>
				<ContrastSample label="badge success outline" inner>
					<Badge tone="success" variant="outline">success</Badge>
				</ContrastSample>
				<ContrastSample label="badge neutral solid" inner>
					<Badge tone="neutral" variant="solid">neutral</Badge>
				</ContrastSample>
			</div>
			<div class="theme-sample__row">
				{#each Object.entries(STATUS_BADGES) as [key, look] (key)}
					<ContrastSample label="status badge {look.label}" inner>
						<Badge tone={look.tone}>{look.label}</Badge>
					</ContrastSample>
				{/each}
				{#each Object.entries(PRESET_SOURCE_BADGES) as [key, look] (key)}
					<ContrastSample label="preset badge {look.label}" inner>
						<Badge tone={look.tone}>Preset: {look.label}</Badge>
					</ContrastSample>
				{/each}
			</div>
			<div class="theme-sample__row">
				<RowBadge title="5 models">5</RowBadge>
				<RowBadge>Script</RowBadge>
				<ContrastSample label="row icon muted" kind="icon" inner>
					<RowIcon icon={LucideLock} title="Read-only" />
				</ContrastSample>
				<ContrastSample label="row icon warning" kind="icon" inner>
					<RowIcon icon={LucideTriangleAlert} title="Warning" tone="warning" />
				</ContrastSample>
				<ContrastSample label="row icon error" kind="icon" inner>
					<RowIcon icon={LucideCircleAlert} title="Error" tone="error" />
				</ContrastSample>
				<span class="hint">dots:</span>
				<NoticeDot placement="inline" tone="warning" title="Update" />
				<NoticeDot placement="inline" tone="info" title="Read this" />
			</div>
		</div>
	</ThemeSampleSection>

	<ThemeSampleSection title="Buttons">
		<div class="theme-sample__stack">
			<div class="theme-sample__row">
				{#each BUTTONS as button (button.name)}
					<ContrastSample label="btn {button.name}" inner>
						<button type="button" class="btn btn-sm {button.class}">{button.name}</button>
					</ContrastSample>
				{/each}
			</div>
			<div class="theme-sample__row">
				{#each TONES as tone (tone)}
					<ContrastSample label="tone ghost button {tone}" inner>
						<button
							type="button"
							class="tone-text--{tone} btn h-6 min-h-0 gap-1 btn-ghost px-1.5 font-medium opacity-(--status-bar-alert-opacity) btn-xs"
						>
							<LucideCircleAlert class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
							<span class="text-2xs">{tone}</span>
						</button>
					</ContrastSample>
				{/each}
			</div>
			<div class="theme-sample__row">
				<IconButton label="Settings" icon={LucideSettings} onclick={noop} />
				<IconButton label="Settings, quiet" icon={LucideSettings} quiet onclick={noop} />
				<IconButton label="Delete, danger" icon={LucideCircleAlert} danger onclick={noop} />
				<ToolbarButton label="Toolbar" icon={LucidePlus} />
				<ToolbarButton label="Primary" tone="primary" />
				<ToolbarButton label="Warning" tone="warning" />
				<ToolbarButton label="Quiet" quiet />
				<RowActionButton kind="remove" label="Remove library" onclick={noop} />
				<RowActionButton kind="delete" label="Delete preset" onclick={noop} />
				<RowActionButton kind="discard" label="Discard changes" onclick={noop} />
				<button type="button" class="quiet-action btn btn-ghost btn-xs">quiet-action</button>
			</div>
		</div>
	</ThemeSampleSection>

	<ThemeSampleSection title="Form controls">
		<div class="theme-sample__stack">
			<FormField label="Text input" for="theme-sample-{theme}-input" help="Help text under the control.">
				<input id="theme-sample-{theme}-input" class="input w-full input-sm" value="Value" />
			</FormField>
			<FormField label="Select" for="theme-sample-{theme}-select">
				<select id="theme-sample-{theme}-select" class="select w-full select-sm">
					<option>Option one</option>
					<option>Option two</option>
				</select>
			</FormField>
			<div class="theme-sample__row">
				<input type="checkbox" class="toggle toggle-sm" checked aria-label="Toggle" />
				<input type="checkbox" class="toggle toggle-sm" aria-label="Toggle off" />
				<input type="checkbox" class="checkbox checkbox-sm" checked aria-label="Checkbox" />
				<input type="checkbox" class="checkbox checkbox-sm" aria-label="Checkbox off" />
			</div>
			<input type="range" min="0" max="100" value="40" class="param-range range w-full range-primary range-xs" />
		</div>
	</ThemeSampleSection>

	<ThemeSampleSection title="Lists and status">
		<div class="theme-sample__stack">
			<ul class="menu-list w-48">
				<li><MenuItem label="Action" icon={LucidePlus} onclick={noop} /></li>
				<li><MenuItem label="Selected choice" selected onclick={noop} /></li>
				<li><MenuItem label="Other choice" selected={false} onclick={noop} /></li>
				<li><MenuItem label="Disabled" icon={LucideSettings} disabled onclick={noop} /></li>
			</ul>
			<div class="theme-sample__verification">
				{#each VERIFICATION_STATUSES as opt (opt.value)}
					<ContrastSample label="verification {opt.value} selected" inner>
						<button
							type="button"
							class="flex items-center justify-center gap-1.5 rounded-field border px-2 py-1.5 text-xs font-semibold {opt.selectedButtonClass}"
						>
							<VerificationIcon status={opt.value} class="h-3.5 w-3.5 shrink-0" />
							<span class="truncate">{opt.label}</span>
						</button>
					</ContrastSample>
					<button
						type="button"
						class="flex items-center justify-center gap-1.5 rounded-field border border-base-300 bg-base-100 px-2 py-1.5 text-xs"
					>
						<VerificationIcon status={opt.value} class="h-3.5 w-3.5 shrink-0" />
						<span class="truncate">{opt.label}</span>
					</button>
				{/each}
			</div>
			<RowNotice>
				A neutral row notice.
				{#snippet actions()}
					<ToolbarButton label="Update" tone="primary" />
				{/snippet}
			</RowNotice>
			<RowNotice tone="warning">
				A warning row notice.
				{#snippet actions()}
					<ToolbarButton label="Restore" />
					<ToolbarButton label="Continue" tone="warning" />
				{/snippet}
			</RowNotice>
		</div>
	</ThemeSampleSection>
</div>
