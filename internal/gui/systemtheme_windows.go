//go:build windows

package gui

import "golang.org/x/sys/windows/registry"

// systemIsDark reads the user's app-theme preference: AppsUseLightTheme=0
// means dark. On any read failure keep the historical dark background.
func systemIsDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return true
	}
	return v == 0
}
