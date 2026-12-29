//go:build windows

package agent

// findShell returns PowerShell, the newest there is, or the command prompt on a computer without it.
func findShell(folders []string) shell {
	for _, powerShell := range []struct{ name, label string }{
		{"pwsh.exe", "PowerShell"},
		{"powershell.exe", "Windows PowerShell"},
	} {
		if path := findProgram(folders, powerShell.name); path != "" {
			return shell{path: path, args: []string{"-NoLogo"}, label: powerShell.label}
		}
	}
	return shell{path: commandInterpreter(), label: "Command Prompt"}
}
