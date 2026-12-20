//go:build !windows && !darwin && !linux

package gui

import "context"

func applyWindowTheme(_ context.Context, _ string) {}
