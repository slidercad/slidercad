/**
 * Text colour for the parts of a badge or alert that daisyUI draws in the tone's fill colour
 * (soft, outline and dash badges, soft alerts). A fill is chosen to be a good fill, so each
 * theme sets a separate `--<tone>-text-color` that is legible on its bases. daisyUI colours
 * that text from a layer that beats ours, so the role token has to be applied as an
 * important utility. Base-coloured badges and solid fills need nothing.
 */
export const TONE_TEXT_CLASS = {
	primary: 'text-(--primary-text-color)!',
	secondary: 'text-(--secondary-text-color)!',
	accent: 'text-(--accent-text-color)!',
	neutral: 'text-(--neutral-text-color)!',
	info: 'text-(--info-text-color)!',
	success: 'text-(--success-text-color)!',
	warning: 'text-(--warning-text-color)!',
	error: 'text-(--error-text-color)!',
} as const;

export function toneTextClass(tone: string, drawnInFillColor: boolean): string {
	if (!drawnInFillColor) return '';
	return TONE_TEXT_CLASS[tone as keyof typeof TONE_TEXT_CLASS] ?? '';
}
