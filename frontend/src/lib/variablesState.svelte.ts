import * as api from './api';
import { errorMessage } from './errors';
import { RequestSequence } from './requestSequence';
import type { CreateVariableRequest, UpdateVariableRequest, VariableEntry, VariablesResponse } from './types';

export interface VariablesCallbacks {
	onVariablesUpdated?: () => void;
	onVariableRenamed?: (oldName: string, newName: string) => void;
	onVariableDeleted?: (name: string) => void;
}

/**
 * Reactive controller for SliderCAD's global user variables (`GET/POST/PUT/PATCH/DELETE /api/variables`).
 * Kept separate from StudioState so variable CRUD, modal focus, and usage data stay isolated and testable.
 */
export class VariablesState {
	variables = $state<VariableEntry[]>([]);
	byName = $derived<ReadonlyMap<string, VariableEntry>>(new Map(this.variables.map((v) => [v.name, v])));
	loading = $state(false);
	loaded = $state(false);
	loadError = $state('');
	corruptBackupPath = $state('');
	modalOpen = $state(false);
	/** Variable name to highlight/expand when jumping from a field's "Edit in Variables…". */
	focusedVariable = $state<string | null>(null);

	private refreshSeq = new RequestSequence();

	constructor(private readonly callbacks: VariablesCallbacks = {}) {}

	private applyResponse(resp: VariablesResponse): void {
		this.variables = resp.variables ?? [];
		this.loadError = resp.load_error ?? '';
		this.corruptBackupPath = resp.corrupt_backup_path ?? '';
		this.loaded = true;
	}

	async refresh(): Promise<void> {
		const ticket = this.refreshSeq.begin();
		this.loading = true;
		try {
			const resp = await api.getVariables();
			if (!this.refreshSeq.isLatest(ticket)) return;
			this.applyResponse(resp);
		} catch (err) {
			if (!this.refreshSeq.isLatest(ticket)) return;
			this.loadError = errorMessage(err);
		} finally {
			if (this.refreshSeq.isLatest(ticket)) {
				this.loading = false;
			}
		}
	}

	async create(payload: CreateVariableRequest): Promise<void> {
		const resp = await api.createVariable(payload);
		this.refreshSeq.begin();
		this.applyResponse(resp);
		this.callbacks.onVariablesUpdated?.();
	}

	async update(name: string, payload: UpdateVariableRequest): Promise<void> {
		const resp = await api.updateVariable(name, payload);
		this.refreshSeq.begin();
		this.applyResponse(resp);
		this.callbacks.onVariablesUpdated?.();
	}

	async rename(name: string, newName: string): Promise<void> {
		const resp = await api.renameVariable(name, { new_name: newName });
		this.refreshSeq.begin();
		this.applyResponse(resp);
		this.callbacks.onVariableRenamed?.(name, newName);
	}

	async remove(name: string): Promise<void> {
		const resp = await api.deleteVariable(name);
		this.refreshSeq.begin();
		this.applyResponse(resp);
		this.callbacks.onVariableDeleted?.(name);
	}

	openModal(focusName?: string | null): void {
		this.focusedVariable = focusName ?? null;
		this.modalOpen = true;
		void this.refresh();
	}

	closeModal(): void {
		this.modalOpen = false;
		this.focusedVariable = null;
	}
}
