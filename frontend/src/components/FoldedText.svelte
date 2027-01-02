<script lang="ts">
	import LucideChevronRight from '~icons/lucide/chevron-right';

	/** Lines from the user's Python, folded away under the message they belong to: a traceback, or what it printed. */
	interface Props {
		/** What opens them. */
		label: string;
		text: string;
		open?: boolean;
		/** How tall it may be before it scrolls. */
		class?: string;
	}

	let { label, text, open = $bindable(false), class: className = 'max-h-48' }: Props = $props();
</script>

<details bind:open class="w-full pt-1">
	<summary class="disclosure__summary text-3xs opacity-75">
		<LucideChevronRight class="disclosure__chevron" aria-hidden="true" />
		<span>{label}</span>
	</summary>
	<pre
		class="mt-1 overflow-x-auto rounded bg-base-300/60 p-2 font-mono text-3xs whitespace-pre-wrap select-text {className}">{text}</pre>
</details>
