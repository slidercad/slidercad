/** The favicon's address in dev mode, apart from the release one so a browser does not mix up their caches. */
export const DEV_FAVICON_PATH = '/favicon-dev.svg';

const BRAND_BLUE = /#6eb5ff/gi;
/** The same orange as the desktop dev icon (internal/desktop/devicon.go). */
const DEV_ORANGE = '#fb8d34';

/** Recolours the brand blue in the favicon to the dev orange. */
export function tintDevFavicon(svg: string): string {
	return svg.replace(BRAND_BLUE, DEV_ORANGE);
}
