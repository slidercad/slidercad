//go:build !windows && !server

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func configureWindowsOptions(_ *application.Options) {}
