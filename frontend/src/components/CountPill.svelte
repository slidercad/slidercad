<script lang="ts">
	/** A quiet count beside a label, such as a library's number of models. Styled by tokens in styles.css. */
	interface Props {
		count: number;
		/** Hover text, e.g. "5 models". */
		title?: string;
	}

	let { count, title }: Props = $props();
</script>

<span class="count-pill" {title}>{count}</span>
