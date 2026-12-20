//go:build !windows && !darwin && !linux

package gui

func systemIsDark() bool { return true }
