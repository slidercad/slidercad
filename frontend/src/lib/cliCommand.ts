import type { CliStatus } from './types';

/** What Settings says about reaching `slidercad-cli` from a terminal. */
export function cliStatusHint(status: CliStatus, os: string): string {
	if (!status.path) return `This build of SliderCAD does not include ${status.command}.`;
	if (status.on_path) return `Run ${status.command} from any terminal.`;
	if (status.can_install) {
		return `Install the command to run ${status.command} by name (macOS asks for an administrator password), or use its full path.`;
	}
	if (os === 'windows') {
		return `${status.command} is not on your PATH. Open a new terminal if you just installed SliderCAD, or use its full path.`;
	}
	return `${status.command} is not on your PATH. Use its full path, or add its folder to PATH.`;
}
