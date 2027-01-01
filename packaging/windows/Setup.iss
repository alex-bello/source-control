#ifndef AppTag
  #error AppTag must be supplied by Build.ps1
#endif
#ifndef Binary
  #error Binary must be supplied by Build.ps1
#endif

[Setup]
AppId={{42E70A2F-3340-46F3-8989-AB5715C5D8C0}
AppName=Source Control CLI
AppVersion={#AppTag}
AppPublisher=Source Control CLI
DefaultDirName={localappdata}\Programs\sc
DefaultGroupName=Source Control CLI
PrivilegesRequired=lowest
ArchitecturesInstallIn64BitMode=x64
ArchitecturesAllowed=x64
OutputDir=.
OutputBaseFilename=sc-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ChangesEnvironment=yes
UninstallDisplayIcon={app}\sc.exe
DisableProgramGroupPage=yes
Uninstallable=yes

[Files]
Source: "{#Binary}"; DestDir: "{app}"; DestName: "sc.exe"; Flags: ignoreversion

[Code]
function NormalizePathEntry(Value: string): string;
begin
  Result := Trim(Value);
  if Length(Result) >= 2 then
    if (Result[1] = '"') and (Result[Length(Result)] = '"') then
      Result := Copy(Result, 2, Length(Result) - 2);
  while Length(Result) > 1 do
    if Result[Length(Result)] = '\' then
      Delete(Result, Length(Result), 1)
    else
      Break;
end;

function PathParts(PathValue: string): TArrayOfString;
var
  Separator: Integer;
begin
  SetArrayLength(Result, 0);
  while PathValue <> '' do begin
    Separator := Pos(';', PathValue);
    if Separator = 0 then begin
      SetArrayLength(Result, GetArrayLength(Result) + 1);
      Result[GetArrayLength(Result) - 1] := PathValue;
      PathValue := '';
    end else begin
      SetArrayLength(Result, GetArrayLength(Result) + 1);
      Result[GetArrayLength(Result) - 1] := Copy(PathValue, 1, Separator - 1);
      Delete(PathValue, 1, Separator);
    end;
  end;
end;

function HasPathEntry(PathValue, Entry: string): Boolean;
var
  Parts: TArrayOfString;
  I: Integer;
begin
  Result := False;
  Entry := NormalizePathEntry(Entry);
  Parts := PathParts(PathValue);
  for I := 0 to GetArrayLength(Parts) - 1 do
    if CompareText(NormalizePathEntry(Parts[I]), Entry) = 0 then
      Result := True;
end;

procedure AddInstallDirToPath;
var
  PathValue, InstallDir: string;
begin
  InstallDir := ExpandConstant('{app}');
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', PathValue) then
    PathValue := '';
  if not HasPathEntry(PathValue, InstallDir) then begin
    if PathValue <> '' then
      if PathValue[Length(PathValue)] <> ';' then
        PathValue := PathValue + ';';
    PathValue := PathValue + InstallDir;
    RegWriteExpandStringValue(HKCU, 'Environment', 'Path', PathValue);
  end;
end;

procedure RemoveInstallDirFromPath;
var
  PathValue, InstallDir, NewPath, Entry: string;
  Parts: TArrayOfString;
  I: Integer;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', PathValue) then
    Exit;
  InstallDir := ExpandConstant('{app}');
  Parts := PathParts(PathValue);
  NewPath := '';
  for I := 0 to GetArrayLength(Parts) - 1 do begin
    Entry := Trim(Parts[I]);
    if (Entry <> '') and (CompareText(NormalizePathEntry(Entry), NormalizePathEntry(InstallDir)) <> 0) then begin
      if NewPath <> '' then
        NewPath := NewPath + ';';
      NewPath := NewPath + Entry;
    end;
  end;
  if NewPath = '' then
    RegDeleteValue(HKCU, 'Environment', 'Path')
  else
    RegWriteExpandStringValue(HKCU, 'Environment', 'Path', NewPath);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
    AddInstallDirToPath;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    RemoveInstallDirFromPath;
end;
