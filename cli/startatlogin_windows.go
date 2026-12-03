//go:build windows

package main

import (
	native "goframework.io/system-native-windows"
)

// the Run key, Explorer's record of the person's "disabled" for its values,
// and system-desktop-entries' record of the values it wrote
const (
	runKey        = `Software\Microsoft\Windows\CurrentVersion\Run`
	runApproved   = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runAutostarts = `Software\goframework.io\desktop-autostart`
)

// removeStartAtLogin removes every value of this user's Run key that starts
// App Katalog's GUI, whatever its name and whatever folder it names, with
// the records of it; the values removed.
func removeStartAtLogin(string) []string {
	key, err := native.OpenKey(native.HKEY_CURRENT_USER, runKey, native.KEY_QUERY_VALUE|native.KEY_SET_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	names, _ := key.ValueNames()
	var removed []string
	for _, name := range names {
		command, _, err := key.String(name)
		if err != nil || !startsAppKatalog(command) {
			continue
		}
		if key.DeleteValue(name) != nil {
			continue
		}
		removed = append(removed, `HKCU\`+runKey+`\`+name)
		for _, other := range []string{runApproved, runAutostarts} {
			if each, err := native.OpenKey(native.HKEY_CURRENT_USER, other, native.KEY_SET_VALUE); err == nil {
				each.DeleteValue(name)
				each.Close()
			}
		}
	}
	return removed
}

// forgetStartAtLogin: nothing generated from the entries here.
func forgetStartAtLogin() {}
