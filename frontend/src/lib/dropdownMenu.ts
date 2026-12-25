/**
 * For a daisyUI `.dropdown`, which is open while something in it has the focus. Escape or a pick closes it
 * and leaves the focus on its trigger, the dropdown's first child, where a click, Enter or Space opens it
 * again.
 */
export function dropdownMenu(dropdown: HTMLElement): () => void {
	const trigger = dropdown.firstElementChild as HTMLElement;
	const isClosed = () => dropdown.classList.contains('dropdown-close');
	const open = () => dropdown.classList.remove('dropdown-close');
	function close() {
		trigger.focus();
		dropdown.classList.add('dropdown-close');
	}

	function onClick(event: MouseEvent) {
		const target = event.target as Element;
		if (trigger.contains(target)) open();
		else if (target.closest('.dropdown-content button')) close();
	}

	function onKeyDown(event: KeyboardEvent) {
		if (event.key === 'Escape' && !isClosed()) {
			event.stopPropagation();
			close();
		} else if (event.target === trigger && (event.key === 'Enter' || event.key === ' ')) {
			open();
		} else {
			return;
		}
		event.preventDefault();
	}

	// Stays closed for a dialog that a pick opened, which hands the focus back when it closes, and for
	// switching to another window, which leaves the focus where it is.
	function onFocusOut({ target, relatedTarget }: FocusEvent) {
		if (document.activeElement === target) return;
		const to = relatedTarget as Element | null;
		if (!dropdown.contains(to) && !to?.closest('dialog')) open();
	}

	dropdown.addEventListener('click', onClick);
	dropdown.addEventListener('keydown', onKeyDown);
	dropdown.addEventListener('focusout', onFocusOut);
	return () => {
		dropdown.removeEventListener('click', onClick);
		dropdown.removeEventListener('keydown', onKeyDown);
		dropdown.removeEventListener('focusout', onFocusOut);
	};
}
