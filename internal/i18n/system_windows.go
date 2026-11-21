//go:build windows

package i18n

import "golang.org/x/sys/windows"

// preferredUILanguages returns the user's Windows display languages,
// e.g. ["zh-CN", "en-US"].
func preferredUILanguages() []string {
	l, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return l
}
