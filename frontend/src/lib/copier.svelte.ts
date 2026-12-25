import { copyText } from './clipboard';

/** How long a Copy button says that it has copied. */
const COPIED_MS = 1500;

/** What a Copy button does: puts text on the clipboard, and then has `copied` true for a moment. */
export class Copier {
	copied = $state(false);
	#timer: ReturnType<typeof setTimeout> | undefined;

	async copy(text: string): Promise<void> {
		await copyText(text);
		this.copied = true;
		clearTimeout(this.#timer);
		this.#timer = setTimeout(() => (this.copied = false), COPIED_MS);
	}

	/** For when what was copied is no longer what the button would copy. */
	reset(): void {
		this.copied = false;
	}
}
