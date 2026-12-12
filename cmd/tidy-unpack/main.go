// Command tidy-unpack is a smart, clean archive extractor driven by 7-Zip.
//
//	tidy-unpack                          open the main window
//	tidy-unpack --settings               open the main window on the settings page
//	tidy-unpack [--mode M] FILE...       extract files (used by the context menu)
//	tidy-unpack --install-menu           register the Explorer context menu
//	tidy-unpack --uninstall-menu         remove it
//
// Modes: auto (default: follow the auto extraction rule in the settings),
// or one rule for this run: default, parent (create parent folder),
// here (extract here), ask.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"slices"

	"gioui.org/app"
	"github.com/ncruces/zenity"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/config"
	"tidyunpack/internal/i18n"
	"tidyunpack/internal/logx"
	"tidyunpack/internal/ui"
	"tidyunpack/internal/winx"
)

func main() {
	mode := flag.String("mode", "auto", "extraction mode: auto (follow the settings)|default|parent|here|ask")
	cfgPath := flag.String("config", config.DefaultPath(), "path of the settings file")
	openSettings := flag.Bool("settings", false, "open the window on the settings page")
	install := flag.Bool("install-menu", false, "register the Explorer context menu and exit")
	uninstall := flag.Bool("uninstall-menu", false, "remove the Explorer context menu and exit")
	showVersion := flag.Bool("version", false, "print the version and exit (read by the installer script)")
	flag.Parse()

	if *showVersion {
		fmt.Println(ui.Version)
		return
	}

	cfg, cfgErr := config.Load(*cfgPath)
	i18n.Set(cfg.UI.Language)

	logErr := error(nil)
	if cfg.Log.Enabled {
		logErr = logx.SetEnabled(true)
	}
	slog.Info("started", "app", appinfo.Name, "version", ui.Version, "go", runtime.Version(),
		"os", runtime.GOOS, "arch", runtime.GOARCH, "args", os.Args[1:])
	slog.Info("settings loaded", "path", *cfgPath, "language", i18n.Current(), "rule", cfg.Rule.Global,
		"sevenZip", cfg.Integration.SevenZipPath, "passwordMode", cfg.PasswordBook.Mode,
		"savedPasswords", len(cfg.PasswordBook.Passwords))
	if cfgErr != nil {
		slog.Warn("cannot read the settings, using defaults", "path", *cfgPath, "err", cfgErr)
	}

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
			exit(1)
		}
		exit(0)
	}

	files := flag.Args()
	// one main window per settings file: another start brings it to the front
	if len(files) == 0 && !winx.ClaimMain(config.Key(*cfgPath), *openSettings) {
		exit(0)
	}

	if cfgErr != nil {
		// keep going with defaults, but tell the user
		zenity.Warning(i18n.T("Could not read the settings, using defaults:")+"\n"+cfgErr.Error(),
			zenity.Title(appinfo.Name))
	}
	if logErr != nil {
		// logging stays off for this run
		zenity.Warning(i18n.T("Cannot create the log file:")+"\n"+logErr.Error(), zenity.Title(appinfo.Name))
	}

	rule, ok := parseMode(*mode, cfg)
	if !ok {
		slog.Error("unknown mode", "mode", *mode)
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", *mode)
		exit(2)
	}

	go func() {
		var err error
		if len(files) == 0 {
			err = ui.RunMain(cfg, *openSettings)
		} else {
			err = ui.RunTask(cfg, files, rule)
		}
		if err != nil {
			slog.Error("window ended with an error", "err", err)
			fmt.Fprintln(os.Stderr, err)
			exit(1)
		}
		exit(0)
	}()
	app.Main()
}

// exit logs the exit, closes the log file and ends the process.
func exit(code int) {
	slog.Info("exiting", "code", code)
	logx.SetEnabled(false)
	os.Exit(code)
}

func parseMode(m string, cfg *config.Config) (config.Rule, bool) {
	if m == "" || m == "auto" {
		return cfg.Rule.Global, true
	}
	// "per-type" is only reachable through "auto" (it needs the settings)
	r := config.Rule(m)
	return r, r != config.RulePerType && slices.Contains(config.Rules, r)
}
