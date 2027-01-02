import * as api from './api';
import { errorMessage } from './errors';
import { RequestSequence } from './requestSequence';
import type { VariableEdit, VariableEntry, VariableLibrary, VariableImpact, VariablesResponse } from './types';
import { VariableCatalog } from './variables';

export class VariablesState {
	variables = $state<VariableEntry[]>([]);
	libraries = $state<VariableLibrary[]>([]);
	catalog = $derived(new VariableCatalog(this.variables));
	loading = $state(false);
	loaded = $state(false);
	loadError = $state('');
	corruptBackupPath = $state('');
	modalOpen = $state(false);
	focus = $state<{ libraryId: string; name: string } | null>(null);

	private refreshSeq = new RequestSequence();

	constructor(
		private readonly changed?: (edit: VariableEdit, before: VariableCatalog) => Promise<void>,
		private readonly conflict?: (edit: VariableEdit) => string | null,
	) {}

	private applyResponse(resp: VariablesResponse): void {
		this.variables = resp.variables;
		this.libraries = resp.libraries;
		this.loadError = resp.load_error ?? '';
		this.corruptBackupPath = resp.corrupt_backup_path ?? '';
		this.loaded = true;
	}

	async refresh(): Promise<void> {
		const ticket = this.refreshSeq.begin();
		this.loading = true;
		try {
			const resp = await api.getVariables();
			if (this.refreshSeq.isLatest(ticket)) this.applyResponse(resp);
		} catch (err) {
			if (this.refreshSeq.isLatest(ticket)) this.loadError = errorMessage(err);
		} finally {
			if (this.refreshSeq.isLatest(ticket)) this.loading = false;
		}
	}

	/** A returned impact always needs review, even an empty replacement for a stale plan. */
	async change(edit: VariableEdit, plan?: string): Promise<VariableImpact | null> {
		const conflict = this.conflict?.(edit);
		if (!plan && (edit.scope === 'library' || edit.action === 'promote')) {
			const preview = await api.changeVariable(edit, { dry_run: true });
			if (!('plan' in preview)) throw new Error('Missing variable change preview');
			if (conflict) return { ...preview, problems: [...preview.problems, conflict] };
			if (
				preview.presets.length
				|| preview.source_changes.length
				|| preview.problems.length
				|| preview.unchecked.length
			)
				return preview;
			plan = preview.plan;
		}
		if (conflict) throw new Error(conflict);
		const before = this.catalog;
		const resp = await api.changeVariable(edit, plan ? { expected_plan: plan } : {});
		if ('plan' in resp) return resp;
		this.refreshSeq.begin();
		this.loading = false;
		this.applyResponse(resp);
		await this.changed?.(edit, before);
		return null;
	}

	openModal(focus?: { libraryId: string; name: string }): void {
		this.focus = focus ?? null;
		this.modalOpen = true;
		void this.refresh();
	}

	closeModal(): void {
		this.modalOpen = false;
		this.focus = null;
	}
}
