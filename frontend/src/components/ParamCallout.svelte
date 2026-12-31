<script lang="ts">
	import type { CalloutSeverity, ParamCallout } from '../lib/types';
	import LucideCircleAlert from '~icons/lucide/circle-alert';
	import LucideInfo from '~icons/lucide/info';
	import LucideTriangleAlert from '~icons/lucide/triangle-alert';

	/**
	 * The short note a model shows under a parameter or group, without hovering.
	 * Point the control's `aria-describedby` at `id` so that screen readers read it too.
	 */
	interface Props {
		callout: ParamCallout;
		id?: string;
		class?: string;
	}

	let { callout, id, class: className = '' }: Props = $props();

	/** Read out before the text, so that the severity is not told by colour and icon alone. */
	const SEVERITY_LABEL: Record<CalloutSeverity, string> = {
		info: 'Note',
		warning: 'Warning',
		critical: 'Critical',
	};

	const SEVERITY_ICON = {
		info: LucideInfo,
		warning: LucideTriangleAlert,
		critical: LucideCircleAlert,
	};

	let Icon = $derived(SEVERITY_ICON[callout.severity]);
</script>

<div {id} class="param-callout param-callout--{callout.severity} {className}" data-severity={callout.severity}>
	<Icon class="param-callout__icon" aria-hidden="true" />
	<span class="sr-only">{SEVERITY_LABEL[callout.severity]}: </span>
	<span class="param-callout__text">{callout.text}</span>
</div>
