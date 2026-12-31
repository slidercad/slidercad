/** The part of Wails' runtime that its edge resizing goes by. The environment comes later than the script. */
interface WailsRuntime {
	environment?: { OS?: string };
	setResizable?: (value: boolean) => void;
}

/** What Wails' edge resizing sets the page's cursor to. */
const EDGE_RESIZE_CURSORS = ['ew-resize', 'ns-resize', 'nwse-resize', 'nesw-resize'];

const wailsRuntime = () => (window as unknown as { _wails?: WailsRuntime })._wails;
const isLinux = () => wailsRuntime()?.environment?.OS === 'linux';

function clearEdgeResizeCursor(): void {
	if (isLinux() && EDGE_RESIZE_CURSORS.includes(document.body.style.cursor)) document.body.style.cursor = '';
}

/**
 * Turns off the edge resizing in Wails' script on Linux, where `WindowResizeHandles` does it instead. Wails sets
 * the cursor on `<body>`, which everything without a cursor of its own inherits, and misses the pointer leaving
 * the window or GTK taking it for the resize, so the resize cursor stays. Dragging by the title bar does not
 * depend on it. Call before `runtimeScript` loads.
 */
export function guardLinuxEdgeResize(runtimeScript: HTMLScriptElement): void {
	let guarded: WailsRuntime['setResizable'];

	const attach = () => {
		const runtime = wailsRuntime();
		if (!runtime?.setResizable) return;
		if (runtime.setResizable !== guarded) {
			const original = runtime.setResizable;
			guarded = (value) => {
				original(value && !isLinux());
				clearEdgeResizeCursor();
			};
			runtime.setResizable = guarded;
		}
		// Wails may have turned it on before this was in place, or before it said which system this is.
		if (isLinux()) runtime.setResizable(false);
	};

	// Whichever comes last finds both the function and the environment there.
	runtimeScript.addEventListener('load', attach);
	window.addEventListener('wails:runtime-config-ready', attach);

	// In case a cursor is set all the same: the page hears nothing more of the pointer after any of these.
	window.addEventListener('blur', clearEdgeResizeCursor);
	document.documentElement.addEventListener('mouseleave', clearEdgeResizeCursor);
	document.addEventListener('visibilitychange', () => {
		if (document.hidden) clearEdgeResizeCursor();
	});
}
