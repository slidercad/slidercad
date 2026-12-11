/**
 * `xs` matches daisyUI's btn-xs (toolbars, list rows); `header` is the same button
 * with a larger glyph, for a list's header actions; `titlebar` is the window and
 * dialog title bar size.
 */
export type IconButtonSize = 'xs' | 'header' | 'titlebar';

export interface IconButtonStyle {
	size?: IconButtonSize;
	/** Turns red on hover, for closing a window or dialog. */
	danger?: boolean;
	/** Rests faded until hovered, for secondary actions in a list row. */
	quiet?: boolean;
}

const SIZE_CLASS: Record<IconButtonSize, string> = {
	xs: 'btn-xs [&_svg]:size-(--icon-button-icon-size)',
	header: 'btn-xs [&_svg]:size-(--icon-button-header-icon-size)',
	titlebar: 'size-(--icon-button-titlebar-size) min-h-0 p-0 [&_svg]:size-(--icon-button-titlebar-icon-size)',
};

/**
 * Classes for an icon-only button. IconButton uses them, and so do the header's
 * dropdown triggers, which must be focusable <div>s rather than buttons (Safari
 * and WKWebView do not focus a <button> on click, so the dropdown would not open).
 * Any SVG inside is sized by the --icon-button-* tokens.
 */
export function iconButtonClass({ size = 'xs', danger = false, quiet = false }: IconButtonStyle = {}): string {
	return [
		'btn btn-square btn-ghost relative shrink-0',
		SIZE_CLASS[size],
		danger ? 'hover:bg-(--icon-button-danger-hover-bg) hover:text-error-content' : '',
		quiet
			? 'opacity-(--icon-button-quiet-opacity) hover:opacity-100 disabled:opacity-(--icon-button-quiet-disabled-opacity)'
			: '',
	]
		.filter(Boolean)
		.join(' ');
}
