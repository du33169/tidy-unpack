// Command tidy-unpack is a smart, clean archive extractor driven by 7-Zip.
//
//	tidy-unpack                          open the main window
//	tidy-unpack --settings               open the main window on the settings page
//	tidy-unpack [--mode M] FILE...       extract files (used by the context menu)
//	tidy-unpack --install-menu           register the Explorer context menu
//	tidy-unpack --uninstall-menu         remove it
//
// Modes: config (default, follow settings), auto, archive, flatten, ask.
package main

import (
	"flag"
	"fmt"
	"os"

	"gioui.org/app"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/ui"
	"tidyunpack/internal/winx"
)

var version = "dev"

func main() {
	mode := flag.String("mode", "config", "extraction mode: config|auto|archive|flatten|ask")
	cfgPath := flag.String("config", config.DefaultPath(), "path of the settings file")
	openSettings := flag.Bool("settings", false, "open the window on the settings page")
	install := flag.Bool("install-menu", false, "register the Explorer context menu and exit")
	uninstall := flag.Bool("uninstall-menu", false, "remove the Explorer context menu and exit")
	flag.Parse()
	ui.Version = version

	cfg, cfgErr := config.Load(*cfgPath)
	i18n.Set(cfg.Language)

	if *install || *uninstall {
		exe, _ := os.Executable()
		var err error
		if *install {
			err = winx.InstallContextMenu(exe)
		} else {
			err = winx.UninstallContextMenu()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if cfgErr != nil {
		// keep going with defaults, but tell the user
		zenity.Warning(i18n.T("Could not read the settings, using defaults:")+"\n"+cfgErr.Error(),
			zenity.Title("Tidy Unpack"))
	}

	policy, ok := parseMode(*mode, cfg)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", *mode)
		os.Exit(2)
	}

	files := flag.Args()
	go func() {
		var err error
		if len(files) == 0 {
			err = ui.RunMain(cfg, *openSettings)
		} else {
			err = ui.RunTask(cfg, files, policy)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

func parseMode(m string, cfg *config.Config) (config.Policy, bool) {
	switch m {
	case "", "config":
		return cfg.Policy, true
	case "auto":
		return config.PolicyAuto, true
	case "archive":
		return config.PolicyKeepArchive, true
	case "flatten":
		return config.PolicyFlatten, true
	case "ask":
		return config.PolicyAsk, true
	}
	return "", false
}
