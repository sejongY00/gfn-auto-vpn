; GFN Auto VPN - Windows Installer Script (Inno Setup 6)
;
; Build via .\build.ps1 (recommended) or directly with ISCC.exe:
;   ISCC.exe /DMyAppVersion=1.1.4 scripts\installer.iss

#ifndef MyAppVersion
  #define MyAppVersion "1.0.0"
#endif

#ifndef MyAppExePath
  #define MyAppExePath "..\dist\GFN-Auto-VPN.exe"
#endif

#ifndef MyOutputDir
  #define MyOutputDir "..\dist"
#endif

#ifndef MyOutputBaseFilename
  #define MyOutputBaseFilename "GFN-Auto-VPN-v" + MyAppVersion + "-windows-amd64-setup"
#endif

; Extract numeric version prefix for VersionInfoVersion (strip -prerelease / +build suffixes)
#define _DashPos Pos("-", MyAppVersion)
#if _DashPos > 0
  #define MyAppVersionNumeric Copy(MyAppVersion, 1, _DashPos - 1)
#else
  #define MyAppVersionNumeric MyAppVersion
#endif
#define _PlusPos Pos("+", MyAppVersionNumeric)
#if _PlusPos > 0
  #define MyAppVersionNumeric Copy(MyAppVersionNumeric, 1, _PlusPos - 1)
#endif

#define MyAppName "GFN Auto VPN"
#define MyAppExeName "GFN-Auto-VPN.exe"
#define MyAppPublisher "sejongY00"
#define MyAppURL "https://github.com/sejongY00/gfn-auto-vpn"

[Setup]
; Fixed GUID for clean in-place upgrades across versions
AppId={{315C116F-8005-47B6-B911-3292853B6B9F}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}/issues
AppUpdatesURL={#MyAppURL}/releases
VersionInfoVersion={#MyAppVersionNumeric}
VersionInfoProductName={#MyAppName}
VersionInfoDescription={#MyAppName} Setup
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
; Default to per-user install (%LOCALAPPDATA%\Programs\GFN Auto VPN, no UAC);
; allow opting into all-users install during interactive setup.
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir={#MyOutputDir}
OutputBaseFilename={#MyOutputBaseFilename}
SetupIconFile=app.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
UninstallDisplayName={#MyAppName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ShowLanguageDialog=auto
; Silent self-update contract: close running app cleanly and let [Run] relaunch it once
CloseApplications=yes
CloseApplicationsFilter={#MyAppExeName}
RestartApplications=no

[Languages]
#if FileExists(AddBackslash(CompilerPath) + "Languages\Korean.isl")
Name: "korean"; MessagesFile: "compiler:Languages\Korean.isl"
#endif
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#MyAppExePath}"; DestDir: "{app}"; DestName: "{#MyAppExeName}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[UninstallDelete]
; Clean up any leftover legacy self-update backup binary if present.
; User configuration in %APPDATA%\gfn-auto-vpn is preserved across upgrades and uninstalls.
Type: files; Name: "{app}\{#MyAppExeName}.old"

[Run]
; Interactive post-install launch option
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent
; Silent upgrade auto-relaunch (used by in-app self-updater)
Filename: "{app}\{#MyAppExeName}"; Flags: nowait skipifnotsilent
