//go:build windows

package winx

import (
	"fmt"
	"log/slog"
	"strings"

	"golang.org/x/sys/windows/registry"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/archive"
	"tidyunpack/internal/i18n"
)

// The menu is registered per user (HKCU, no admin rights needed) under
// SystemFileAssociations\<ext>\shell, as a cascading sub menu.
// On Windows 11 it appears under "Show more options" (classic menu).

const (
	menuKey   = appinfo.Key
	menuTitle = appinfo.Name
)

// MenuItem is one entry of the cascading menu.
type MenuItem struct {
	Key   string // registry sub key, also defines sort order
	Label string
	Mode  string // value passed to --mode
}

var MenuItems = []MenuItem{
	{"01auto", i18n.M("Smart extract"), "auto"},
	{"02ask", i18n.M("Preview and extract…"), "ask"},
}

// MenuState describes the registration.
type MenuState int

const (
	MenuNotInstalled MenuState = iota
	MenuInstalled
	MenuOutdated // registered, but points to another executable
)

func classesPath(ext string) string {
	return `Software\Classes\SystemFileAssociations\` + ext + `\shell\` + menuKey
}

func command(exe, mode string) string {
	return fmt.Sprintf(`"%s" --mode %s "%%1"`, exe, mode)
}

// ContextMenuState inspects the registration for the given exe.
func ContextMenuState(exe string) MenuState {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		classesPath(".zip")+`\shell\`+MenuItems[0].Key+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return MenuNotInstalled
	}
	defer k.Close()
	v, _, err := k.GetStringValue("")
	if err != nil {
		return MenuNotInstalled
	}
	if !strings.EqualFold(v, command(exe, MenuItems[0].Mode)) {
		return MenuOutdated
	}
	return MenuInstalled
}

// ContextMenuLabelsStale reports whether the registered labels differ from
// the current ones (renamed entry, removed entries, or language changed in
// another instance).
func ContextMenuLabelsStale() bool {
	// Obsolete entries of older versions must be gone as well.
	if sk, err := registry.OpenKey(registry.CURRENT_USER,
		classesPath(".zip")+`\shell`, registry.ENUMERATE_SUB_KEYS); err == nil {
		subs, _ := sk.ReadSubKeyNames(-1)
		sk.Close()
		if len(subs) != len(MenuItems) {
			return true
		}
		for _, s := range subs {
			known := false
			for _, it := range MenuItems {
				if strings.EqualFold(s, it.Key) {
					known = true
					break
				}
			}
			if !known {
				return true
			}
		}
	}
	for _, it := range MenuItems {
		k, err := registry.OpenKey(registry.CURRENT_USER,
			classesPath(".zip")+`\shell\`+it.Key, registry.QUERY_VALUE)
		if err != nil {
			return true
		}
		v, _, err := k.GetStringValue("MUIVerb")
		k.Close()
		if err != nil || v != i18n.T(it.Label) {
			return true
		}
	}
	return false
}

// InstallContextMenu (re)registers the menu for all archive extensions.
func InstallContextMenu(exe string) error {
	for _, ext := range archive.MenuExtensions {
		if err := installFor(ext, exe); err != nil {
			slog.Error("installing the context menu failed", "ext", ext, "err", err)
			return fmt.Errorf("%s: %w", ext, err)
		}
	}
	NotifyAssocChanged()
	slog.Info("context menu installed", "exe", exe, "extensions", len(archive.MenuExtensions))
	return nil
}

func installFor(ext, exe string) error {
	base := classesPath(ext)
	deleteTree(registry.CURRENT_USER, base) // start clean
	k, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("MUIVerb", menuTitle); err != nil {
		return err
	}
	k.SetStringValue("SubCommands", "")
	k.SetStringValue("Icon", fmt.Sprintf(`"%s",0`, exe))
	for _, it := range MenuItems {
		sk, _, err := registry.CreateKey(k, `shell\`+it.Key, registry.ALL_ACCESS)
		if err != nil {
			return err
		}
		sk.SetStringValue("MUIVerb", i18n.T(it.Label))
		sk.SetStringValue("MultiSelectModel", "Player")
		ck, _, err := registry.CreateKey(sk, "command", registry.ALL_ACCESS)
		sk.Close()
		if err != nil {
			return err
		}
		err = ck.SetStringValue("", command(exe, it.Mode))
		ck.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// UninstallContextMenu removes all registrations.
func UninstallContextMenu() error {
	for _, ext := range archive.MenuExtensions {
		deleteTree(registry.CURRENT_USER, classesPath(ext))
	}
	NotifyAssocChanged()
	slog.Info("context menu uninstalled")
	return nil
}

// deleteTree deletes a key and all its sub keys.
func deleteTree(root registry.Key, path string) {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, s := range subs {
		deleteTree(root, path+`\`+s)
	}
	registry.DeleteKey(root, path)
}
