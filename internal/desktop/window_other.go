//go:build !windows && !server

package desktop

import "github.com/wailsapp/wails/v3/pkg/application"

func configureWindowsOptions(_ *application.Options, _ bool) {}

// applyDevWindowIcon does nothing here: Wails already takes the icon from its options.
func applyDevWindowIcon(_ *application.WebviewWindow, _ []byte) {}
