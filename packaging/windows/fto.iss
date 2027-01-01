#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef Arch
  #define Arch "amd64"
#endif
#ifndef BinaryPath
  #define BinaryPath "..\..\dist\fto-windows-amd64.exe"
#endif
#ifndef UiBinaryPath
  #define UiBinaryPath "..\..\dist\fto-ui-windows-amd64.exe"
#endif
#ifndef OutputDir
  #define OutputDir "..\..\dist"
#endif
#ifndef OutputBaseFilename
  #define OutputBaseFilename "fto-windows-" + Arch + "-setup"
#endif

[Setup]
AppId={{7B4E5C2A-8F1D-4E9B-A3C6-2D8F1A4B9E01}
AppName=FTO
AppVersion={#AppVersion}
AppPublisher=PXR05
AppPublisherURL=https://fto.pxr0.dev
DefaultDirName={autopf}\fto
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ChangesEnvironment=yes
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
OutputDir={#OutputDir}
OutputBaseFilename={#OutputBaseFilename}
SetupIconFile=fto.ico
UninstallDisplayIcon={app}\fto-ui.exe
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "addtopath"; Description: "Add fto and fto-ui to PATH"; Flags: checkedonce
Name: "desktopicon"; Description: "Create a desktop shortcut for FTO"; Flags: unchecked
Name: "autostart"; Description: "Start fto background service at login"; Flags: unchecked
Name: "contextmenu"; Description: "Add 'Send with FTO' to File Explorer context menu"; Flags: checkedonce

[Files]
Source: "{#BinaryPath}"; DestDir: "{app}"; DestName: "fto.exe"; Flags: ignoreversion
Source: "{#UiBinaryPath}"; DestDir: "{app}"; DestName: "fto-ui.exe"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\FTO"; Filename: "{app}\fto-ui.exe"
Name: "{autodesktop}\FTO"; Filename: "{app}\fto-ui.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Classes\*\shell\SendWithFTO"; ValueType: string; ValueName: ""; ValueData: "Send with FTO"; Tasks: contextmenu; Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Classes\*\shell\SendWithFTO"; ValueType: string; ValueName: "Icon"; ValueData: "{app}\fto-ui.exe"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\*\shell\SendWithFTO\command"; ValueType: string; ValueName: ""; ValueData: """{app}\fto-ui.exe"" --send ""%1"""; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Directory\shell\SendWithFTO"; ValueType: string; ValueName: ""; ValueData: "Send with FTO"; Tasks: contextmenu; Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Classes\Directory\shell\SendWithFTO"; ValueType: string; ValueName: "Icon"; ValueData: "{app}\fto-ui.exe"; Tasks: contextmenu
Root: HKCU; Subkey: "Software\Classes\Directory\shell\SendWithFTO\command"; ValueType: string; ValueName: ""; ValueData: """{app}\fto-ui.exe"" --send ""%1"""; Tasks: contextmenu

[Run]
Filename: "{app}\fto.exe"; Parameters: "daemon install"; Flags: runhidden nowait; Tasks: autostart

[UninstallRun]
Filename: "{app}\fto.exe"; Parameters: "daemon uninstall"; Flags: runhidden; RunOnceId: "UninstallFtoDaemon"

[Code]
function EnvRootKey: Integer;
begin
  if IsAdminInstallMode then
    Result := HKEY_LOCAL_MACHINE
  else
    Result := HKEY_CURRENT_USER;
end;

function EnvSubKey: string;
begin
  if IsAdminInstallMode then
    Result := 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
  else
    Result := 'Environment';
end;

function StripTrailingBackslash(const S: string): string;
begin
  Result := S;
  while (Length(Result) > 1) and (Result[Length(Result)] = '\') do
    Delete(Result, Length(Result), 1);
end;

procedure EnvAddPath(const PathToAdd: string);
var
  Paths, Entry, Target, Remainder: string;
  SepPos: Integer;
  Found: Boolean;
begin
  Target := Lowercase(StripTrailingBackslash(Trim(PathToAdd)));
  if Target = '' then
    Exit;

  Paths := '';
  if not RegQueryStringValue(EnvRootKey, EnvSubKey, 'Path', Paths) then
    Paths := '';

  Found := False;
  Remainder := Paths;
  while Remainder <> '' do
  begin
    SepPos := Pos(';', Remainder);
    if SepPos > 0 then
    begin
      Entry := Copy(Remainder, 1, SepPos - 1);
      Delete(Remainder, 1, SepPos);
    end
    else
    begin
      Entry := Remainder;
      Remainder := '';
    end;

    if Lowercase(StripTrailingBackslash(Trim(Entry))) = Target then
    begin
      Found := True;
      Break;
    end;
  end;

  if Found then
    Exit;

  if (Paths <> '') and (Paths[Length(Paths)] <> ';') then
    Paths := Paths + ';';
  Paths := Paths + StripTrailingBackslash(Trim(PathToAdd));

  RegWriteExpandStringValue(EnvRootKey, EnvSubKey, 'Path', Paths);
end;

procedure EnvRemovePath(const PathToRemove: string);
var
  Paths, Entry, Target, Remainder, NewPaths: string;
  SepPos: Integer;
begin
  Target := Lowercase(StripTrailingBackslash(Trim(PathToRemove)));
  if Target = '' then
    Exit;

  if not RegQueryStringValue(EnvRootKey, EnvSubKey, 'Path', Paths) then
    Exit;

  NewPaths := '';
  Remainder := Paths;
  while Remainder <> '' do
  begin
    SepPos := Pos(';', Remainder);
    if SepPos > 0 then
    begin
      Entry := Copy(Remainder, 1, SepPos - 1);
      Delete(Remainder, 1, SepPos);
    end
    else
    begin
      Entry := Remainder;
      Remainder := '';
    end;

    if (Trim(Entry) <> '') and (Lowercase(StripTrailingBackslash(Trim(Entry))) <> Target) then
    begin
      if NewPaths <> '' then
        NewPaths := NewPaths + ';';
      NewPaths := NewPaths + Entry;
    end;
  end;

  if NewPaths <> Paths then
    RegWriteExpandStringValue(EnvRootKey, EnvSubKey, 'Path', NewPaths);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
    EnvAddPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    EnvRemovePath(ExpandConstant('{app}'));
    RegDeleteValue(HKEY_CURRENT_USER, 'Software\Microsoft\Windows\CurrentVersion\Run', 'fto-ui');
  end;
end;
