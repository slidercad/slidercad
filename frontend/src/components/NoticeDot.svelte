<script lang="ts">
	/**
	 * The small dot that says "something here wants a look": warning-coloured for
	 * an update or unsaved change, info-coloured for something to read. Size,
	 * colours and corner offset are tokens in styles.css.
	 */
	interface Props {
		/** `corner` pins it to the top-right of a `relative` parent; `inline` flows with text. */
		placement?: 'corner' | 'inline';
		tone?: 'warning' | 'info';
		/** Read out and shown on hover; without one the dot is decorative. */
		title?: string;
		/** One-off adjustments, such as a ring where the dot sits on an icon. */
		class?: string;
	}

	let { placement = 'corner', tone = 'warning', title, class: className = '' }: Props = $props();
</script>

<span
	class="notice-dot notice-dot--{tone} {placement === 'corner' ? 'notice-dot--corner' : ''} {className}"
	{title}
	role={title ? 'img' : undefined}
	aria-label={title}
	aria-hidden={title ? undefined : 'true'}
></span>
