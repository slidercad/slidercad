/** The program of an agent, as SliderCAD found it on this computer. */
interface AgentProgram {
	version?: string;
	/** With the home folder as "~". */
	path?: string;
}

/** Joins what is known of an agent, such as "Codex · codex-cli 0.180.0 · ~/.local/bin/codex". */
export function agentDetails({ version, path }: AgentProgram, label?: string): string {
	return [label, version, path].filter(Boolean).join(' · ');
}
