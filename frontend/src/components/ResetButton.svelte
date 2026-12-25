<script lang="ts">
	import LucideRotateCcw from '~icons/lucide/rotate-ccw';

	/** The small button after a parameter's name that puts its value back. Shown only when it has changed. */
	interface Props {
		/** Names what it resets, and to what: "Reset Width to 20 mm". */
		label: string;
		onclick: (e: MouseEvent) => void;
	}

	let { label, onclick }: Props = $props();
</script>

<button
	type="button"
	class="inline-flex shrink-0 cursor-pointer items-center justify-center rounded-full p-0.5 text-primary-text transition-colors hover:bg-primary/15 focus-visible:outline-offset-1 focus-visible:outline-primary focus-visible:outline-solid"
	title={label}
	aria-label={label}
	{onclick}
>
	<LucideRotateCcw class="h-3 w-3" aria-hidden="true" />
</button>
