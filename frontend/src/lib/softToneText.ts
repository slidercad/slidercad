/**
 * Text colour for soft badges and alerts. daisyUI colours their text with the
 * theme's fill colour from a layer that beats ours, so the role token has to
 * be applied as an important utility; light themes darken it for legibility.
 * Other tones keep daisyUI's colour.
 */
export const SOFT_TONE_TEXT_CLASS = {
	info: 'text-(--info-text-color)!',
	warning: 'text-(--warning-text-color)!',
	error: 'text-(--error-text-color)!',
	success: 'text-(--success-text-color)!',
} as const;

export function softToneTextClass(tone: string, soft: boolean): string {
	if (!soft) return '';
	return SOFT_TONE_TEXT_CLASS[tone as keyof typeof SOFT_TONE_TEXT_CLASS] ?? '';
}
