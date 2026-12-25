<script lang="ts">
	/** The traceback of a failure in the user's Python, folded away under its message. */
	interface Props {
		traceback: string;
		/** How tall it may be before it scrolls. */
		class?: string;
	}

	let { traceback, class: className = 'max-h-48' }: Props = $props();
</script>

<details class="w-full pt-1">
	<summary class="cursor-pointer text-3xs opacity-75 select-none"> Show Python traceback </summary>
	<pre
		class="mt-1 overflow-x-auto rounded bg-base-300/60 p-2 font-mono text-3xs whitespace-pre-wrap select-text {className}">{traceback}</pre>
</details>
