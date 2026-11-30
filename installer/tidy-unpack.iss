; Inno Setup 7 script for Tidy Unpack.
;
; Per-user install (no admin): %LOCALAPPDATA%\Programs\Tidy Unpack, so the
; settings file (tidy-unpack.json) next to the exe stays writable.
;
; Build:  pixi run installer      (or: ISCC /DAppVersion=x.y.z installer\tidy-unpack.iss)
;         releases: GoReleaser runs it as a post-build hook (.goreleaser.yaml)
; Output: dist\tidy-unpack-<version>-setup.exe
;
; The version is asked from the packaged exe (`tidy-unpack.exe --version`), i.e.
; the git tag `go build` stamped into it. Build from a clean tagged commit:
; VersionInfoVersion only accepts X.Y.Z.
;
; Languages: English plus every translation bundled with Inno Setup
; (EmitLanguagesSection, an ISPP built-in). The setup language follows the
; Windows UI language; the dialog lets the user pick another one.

#define AppName      "Tidy Unpack"
#define AppExe       "tidy-unpack.exe"
; the exe to package (GoReleaser passes /DSourceExe=<absolute path>)
#ifndef SourceExe
  #define SourceExe AddBackslash(SourcePath) + "..\bin\" + AppExe
#endif
#ifndef AppVersion
  #define AppVersion ExecAndGetFirstLine(SourceExe, "--version", "")
#endif
#define AppPublisher "du33169"
#define AppURL       "https://github.com/du33169/tidy-unpack"
#define ConfigFile   "tidy-unpack.json"

[Setup]
; Never change AppId: it identifies the installation for upgrades / uninstall.
AppId={{FE648DF7-F105-4649-B52F-2F9675B5CD2A}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
AppPublisher={#AppPublisher}
AppPublisherURL={#AppURL}
AppSupportURL={#AppURL}/issues
AppUpdatesURL={#AppURL}/releases
VersionInfoVersion={#AppVersion}
ShowLanguageDialog=auto

; paths below are relative to the project root
SourceDir=..
OutputDir=dist
OutputBaseFilename=tidy-unpack-{#AppVersion}-setup

; license page (the user must accept it to continue)
LicenseFile=LICENSE

; per-user only; {autopf} = %LOCALAPPDATA%\Programs in this mode
PrivilegesRequired=lowest
DefaultDirName={autopf}\{#AppName}
DisableProgramGroupPage=yes
UsedUserAreasWarning=no

ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0

WizardStyle=modern
; SetupIconFile=assets\tidy-unpack.ico   ; enable once the icon exists
UninstallDisplayIcon={app}\{#AppExe}
UninstallDisplayName={#AppName}

Compression=lzma2/max
SolidCompression=yes

; close a running instance (Restart Manager) before replacing the exe
CloseApplications=yes
RestartApplications=no

#expr EmitLanguagesSection

[CustomMessages]
; unprefixed = default for every language; translations override below
DeleteSettings=Also delete your Tidy Unpack settings?
CreateStartMenuIcon=Create a Start menu shortcut
chinesesimplified.DeleteSettings=是否同时删除 Tidy Unpack 的设置？
chinesesimplified.CreateStartMenuIcon=创建开始菜单快捷方式

[Tasks]
Name: "startmenuicon"; Description: "{cm:CreateStartMenuIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
; the uncompressed release build (never the UPX one)
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "{#AppExe}"; Flags: ignoreversion
; tidy-unpack.json is intentionally not shipped: upgrades keep the user's settings

[Icons]
Name: "{autoprograms}\{#AppName}"; Filename: "{app}\{#AppExe}"; Tasks: startmenuicon
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\{#AppExe}"; Tasks: desktopicon

[Run]
Filename: "{app}\{#AppExe}"; Description: "{cm:LaunchProgram,{#AppName}}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; the app can register the context menu itself (settings / first-run wizard);
; remove it before the exe goes away so no dead menu entries are left
Filename: "{app}\{#AppExe}"; Parameters: "--uninstall-menu"; Flags: runhidden waituntilterminated; RunOnceId: "UninstallMenu"

[UninstallDelete]
; left behind by an interrupted settings save (<file>.<random>.tmp; older
; versions used <file>.tmp)
Type: files; Name: "{app}\{#ConfigFile}.*.tmp"
Type: files; Name: "{app}\{#ConfigFile}.tmp"

[Code]
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Cfg: String;
begin
  if CurUninstallStep <> usPostUninstall then
    Exit;
  Cfg := ExpandConstant('{app}\{#ConfigFile}');
  // silent uninstalls keep the settings
  if FileExists(Cfg) and not UninstallSilent then
    if MsgBox(CustomMessage('DeleteSettings'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
      DeleteFile(Cfg);
  RemoveDir(ExpandConstant('{app}')); // only if now empty
end;
