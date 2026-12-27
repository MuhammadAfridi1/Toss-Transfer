; Builds Toss-Transfer-Setup.exe with Inno Setup. Run through windows/build.sh.
#define Exe "..\dist\Toss Transfer\Windows\Toss Transfer.exe"
#define FullVersion GetVersionNumbersString(Exe)
#define Version Copy(FullVersion, 1, RPos(".", FullVersion) - 1)

[Setup]
; Never change AppId: it is how a newer setup finds and updates the installed app.
AppId={{7C1B8E52-3F0A-4D6E-9A57-5E2D41C8B906}
AppName=Toss Transfer
AppVersion={#Version}
AppVerName=Toss Transfer {#Version}
AppPublisher=Muhammad Saad Afridi
AppPublisherURL=https://github.com/MuhammadAfridi1/Toss-Transfer
AppSupportURL=https://github.com/MuhammadAfridi1/Toss-Transfer/issues
AppUpdatesURL=https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest
VersionInfoVersion={#FullVersion}
; For this Windows account only, so no administrator password is needed.
PrivilegesRequired=lowest
DefaultDirName={autopf}\Toss Transfer
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
CloseApplications=force
RestartApplications=no
SetupIconFile=icon.ico
UninstallDisplayIcon={app}\Toss Transfer.exe
UninstallDisplayName=Toss Transfer
WizardStyle=modern
Compression=lzma2/max
SolidCompression=yes
OutputDir=..\dist\Toss Transfer\Windows
OutputBaseFilename=Toss-Transfer-Setup

[Tasks]
Name: desktopicon; Description: "{cm:CreateDesktopIcon}"

[Files]
Source: "{#Exe}"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Toss Transfer"; Filename: "{app}\Toss Transfer.exe"
Name: "{autodesktop}\Toss Transfer"; Filename: "{app}\Toss Transfer.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\Toss Transfer.exe"; Description: "{cm:LaunchProgram,Toss Transfer}"; Flags: nowait postinstall skipifsilent

[Code]
// Returns how many copies of the installed app are running, and ends them if
// asked. Copies started from another folder are left alone.
function InstalledCopies(Stop: Boolean): Integer;
var
  Locator, Service, List, Item: Variant;
  I: Integer;
begin
  Result := 0;
  try
    Locator := CreateOleObject('WbemScripting.SWbemLocator');
    Service := Locator.ConnectServer('.', 'root\cimv2');
    List := Service.ExecQuery('SELECT * FROM Win32_Process WHERE Name = "Toss Transfer.exe"');
    for I := 0 to List.Count - 1 do
    begin
      Item := List.ItemIndex(I);
      if not VarIsNull(Item.ExecutablePath) then
        if CompareText(Item.ExecutablePath, ExpandConstant('{app}\Toss Transfer.exe')) = 0 then
        begin
          Result := Result + 1;
          if Stop then
            Item.Terminate(0);
        end;
    end;
  except
    Log('Could not check for running copies: ' + GetExceptionMessage);
  end;
end;

function InitializeUninstall(): Boolean;
begin
  Result := True;
  if InstalledCopies(False) = 0 then
    exit;
  Result := SuppressibleMsgBox('Toss Transfer is open. Close it and continue?' + #13#10 +
    'Any transfer in progress will stop.', mbConfirmation, MB_OKCANCEL, IDOK) = IDOK;
  if Result then
  begin
    InstalledCopies(True);
    Sleep(1000);
  end;
end;
