<script lang="ts">
	import type { Snippet } from 'svelte';
	import LucideChevronDown from '~icons/lucide/chevron-down';
	import InfoTooltip from './InfoTooltip.svelte';

	/**
	 * A titled group of parameters. At the top level it is a pane `section`, drawn in the style the
	 * user chose, as a library in the Explorer is; a group inside a section is always a card.
	 */
	interface Props {
		label: string;
		/** Shown from an info icon, as a parameter's description is. */
		description?: string;
		section?: boolean;
		/** Whether the header opens and closes the body. Otherwise the body always shows. */
		collapsible?: boolean;
		open?: boolean;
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
		section = false,
		collapsible = false,
		open = $bindable(true),
		inactive = false,
		links,
		actions,
		children,
	}: Props = $props();

	let groupClass = $derived(`param-group ${section ? 'nav-pane__section' : 'param-group--card'}`);
	let headerClass = $derived(`param-group__header ${section ? 'nav-pane__band' : ''}`);
</script>

{#snippet header()}
	<!-- svelte-ignore a11y_click_events_have_key_events -->
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="flex min-w-0 flex-1 items-center gap-1.5">
		<span class="min-w-0 text-xs leading-tight font-semibold break-words">{label}</span>
		{#if description || links}
			<span class="inline-flex shrink-0 items-center gap-1.5" onclick={(e) => e.stopPropagation()}>
				{#if description}
					<InfoTooltip text={description} {label} />
				{/if}
				{@render links?.()}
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
	<details class={groupClass} bind:open>
		<summary class={headerClass}>
			{@render header()}
			<LucideChevronDown class="param-group__chevron" aria-hidden="true" />
		</summary>
		{@render body()}
	</details>
{:else}
	<div class={groupClass}>
		<div class={headerClass}>{@render header()}</div>
		{@render body()}
	</div>
{/if}
