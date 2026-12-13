<p align="center">
  <img src="assets/logo/png/tidy-unpack-256.png" width="120" height="120" alt="Tidy Unpack logo">
</p>

<h1 align="center">Tidy Unpack</h1>

<p align="center">
  Smart, clean archive extraction on Windows, powered by an external 7-Zip, with a Gio UI.
</p>

## Development

All tools come from pixi. Personal environment variables go into an optional, git-ignored `.env`
(`KEY=VALUE` lines, loaded on pixi activation by `tools/dotenv.bat`), e.g. to keep Go caches in the
project (`GOMODCACHE=%PIXI_PROJECT_ROOT%\.cache\go\pkg\mod`, `GOCACHE=...`) or to set `GOPROXY`.

| Task | What it does |
| --- | --- |
| `pixi run build` | Release build → `bin/tidy-unpack.exe` (GUI subsystem) |
| `pixi run build-debug` | Console build → `bin/tidy-unpack-debug.exe` (logs and panics visible) |
| `pixi run start` | Build, then open the GUI |
| `pixi run dev -- --mode ask x.zip` | Debug build, then extract with arguments |
| `pixi run test` / `vet` / `fmt` / `tidy` | Tests (end-to-end tests use the installed 7-Zip) / checks |
| `pixi run installer` | Per-user installer → `dist/tidy-unpack-<version>-setup.exe` (needs Inno Setup 7 `ISCC` on PATH; see `installer/tidy-unpack.iss`) |
| `pixi run install-menu` / `uninstall-menu` | Add / remove the Explorer context menu for `bin/tidy-unpack.exe` |

### Versioning

The version is the git tag: tag a release `vX.Y.Z` (semver, with the `v`), then build.
`go build` stamps it into the exe from git (Go ≥ 1.24) and the about page shows it as is:
`0.2.0` on a tagged commit, a pseudo-version such as `0.2.1-0.20261124093000-cb5fc19abcde`
after it, `+dirty` with uncommitted changes, `dev` without git info (e.g. `go run`).
The installer reads the full version from `tidy-unpack.exe --version`. Its Windows file version
uses the numeric part, or `0.0.0` for a `dev` build.

### CI and releases

- `.github/workflows/check.yml`: gofmt, vet and tests on every branch push and pull request.
- `.github/workflows/release.yml`: on a pushed `vX.Y.Z` tag, runs the checks, then
  [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`) publishes a GitHub release with
  `tidy-unpack-X.Y.Z-windows-amd64-setup.exe` (Inno Setup, built by a post-build hook from the uncompressed exe),
  `tidy-unpack-X.Y.Z-windows-amd64-portable.zip` (UPX-compressed exe) and checksums.
- The changelog lists only commits with these prefixes: `breaking`, `feat`, `fix`, and as minor
  changes `minor` / `refactor` / `perf` / `ui` / `style`; anything else is left out.

## Usage

```
tidy-unpack                       open the main window (wizard on first run)
tidy-unpack --settings            open on the settings page
tidy-unpack [--mode M] FILE...    extract; M = auto (default, follow the auto extraction rule) | default | parent | here | ask
tidy-unpack --config PATH         use another settings file (default: tidy-unpack.json next to the exe)
```

## Layout
- `internal/config` – settings, auto extraction rules, per-shape actions
- `internal/archive` – clean base names, multi-volume sets, tar wrappers
- `internal/sevenzip` – 7z detection (PATH → registry → C:\Program Files), extraction and password search
- `internal/engine` – staging → classify → keep/drop wrapper levels → place (conflicts) → recycle originals
- `internal/winx` – context menu (HKCU), recycle bin, Explorer file drop
- `internal/ui` – Gio UI: main window (home / settings / about), wizard, task window, dialogs
  (the about page lists only the modules imported directly by our code, i.e. those in
  `moduleLicenses` in `about.go`, with versions from the build info; add an entry there
  when a new direct dependency is added)
- `internal/i18n` – go-i18n wrapper; English source strings in code, translations in `locales/*.toml`

## Translations
UI strings are written in English directly in the code via `T("...")`, `N(one, other, n)` and `M("...")`
(mark only, translated where displayed). `locales/zh.toml` maps each English string to Chinese.
`pixi run test` fails on missing / unused entries and on mismatched `{{.Placeholders}}`, printing a
ready-to-paste line for each missing string. Language selection is temporarily disabled while the Chinese
translation is reworked: the UI is English-only, and `zh.toml` is still checked so it stays ready to re-enable.
