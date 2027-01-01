<script lang="ts">
	import type { Snippet } from 'svelte';
	import { describedByIds } from '../lib/describedBy';
	import { paramSections } from '../lib/paramSections.svelte';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import ParamLabel from './ParamLabel.svelte';

	/**
	 * A titled group of parameters. At the top level it is a pane `section`, drawn in the style the
	 * user chose, as a library in the Explorer is; a group inside a section is always a card.
	 */
	interface Props {
		label: string;
		/** Shown from the label, as a parameter's description is. */
		description?: string;
		/** The callout shown in the body, which describes the group too. */
		calloutId?: string;
		section?: boolean;
		/** Whether the header opens and closes the body. Otherwise the body always shows. */
		collapsible?: boolean;
		open?: boolean;
		/** Whether the user searches the parameters, which opens the groups with matches in them for as long. */
		searching?: boolean;
		/** Shows the body faded and out of reach, for a group that is switched off. */
		inactive?: boolean;
		/** Follow the label: links to the README, and to the component. */
		links?: Snippet;
		/** At the end of the header: the group's switch. */
		actions?: Snippet;
		children?: Snippet;
	}

	let {
		label,
		description,
		calloutId,
		section = false,
		collapsible = false,
		open = $bindable(true),
		searching = false,
		inactive = false,
		links,
		actions,
		children,
	}: Props = $props();

	const descriptionId = $props.id();
	let describedBy = $derived(describedByIds(description && descriptionId, calloutId));
	let groupClass = $derived(`param-group ${section ? 'nav-pane__section' : 'param-group--card'}`);
	let headerClass = $derived(`param-group__header ${section ? 'nav-pane__band' : ''}`);

	let openInSearch = $state(true);
	$effect(() => {
		if (!searching) openInSearch = true;
	});
	const isOpen = () => (searching ? openInSearch : open);
	function setOpen(value: boolean) {
		if (searching) openInSearch = value;
		else open = value;
	}

	$effect(() => {
		if (!section || !collapsible) return;
		return paramSections.add({
			get open() {
				return isOpen();
			},
			set open(value) {
				setOpen(value);
			},
			get inactive() {
				return inactive;
			},
		});
	});
</script>

{#snippet header()}
	<!-- svelte-ignore a11y_click_events_have_key_events -->
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="flex min-w-0 flex-1 items-center gap-1.5">
		<ParamLabel {label} {description} {descriptionId} class="leading-tight font-semibold" />
		{#if links}
			<span class="inline-flex shrink-0 items-center gap-1.5" onclick={(e) => e.stopPropagation()}>
				{@render links()}
			</span>
		{/if}
	</div>
	{#if actions}
		<!-- svelte-ignore a11y_click_events_have_key_events -->
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<span class="flex shrink-0 items-center gap-1.5" onclick={(e) => e.stopPropagation()}>
			{@render actions()}
		</span>
	{/if}
{/snippet}

{#snippet body()}
	{#if children}
		<div
			class="param-group__body {section ? 'nav-pane__section-body' : ''}"
			class:opacity-45={inactive}
			inert={inactive}
		>
			{@render children()}
		</div>
	{/if}
{/snippet}

{#if collapsible}
	<details class={groupClass} bind:open={isOpen, setOpen}>
		<summary class={headerClass} aria-describedby={describedBy}>
			{@render header()}
			<LucideChevronDown class="param-group__chevron" aria-hidden="true" />
		</summary>
		{@render body()}
	</details>
{:else}
	<div class={groupClass} role="group" aria-label={label} aria-describedby={describedBy}>
		<div class={headerClass}>{@render header()}</div>
		{@render body()}
	</div>
{/if}
