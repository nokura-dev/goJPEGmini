<#
.SYNOPSIS
    Installs goJPEGmini into the current user's profile folder and registers a Start Menu shortcut.
.DESCRIPTION
    No administrator privileges are required.
    Installs to: $env:LOCALAPPDATA\Programs\goJPEGmini
    Shortcut:    $env:APPDATA\Microsoft\Windows\Start Menu\Programs\goJPEGmini.lnk
.PARAMETER Uninstall
    Removes the installed folder and Start Menu shortcut (user settings/stats in %APPDATA%\goJPEGmini are preserved).
#>
[CmdletBinding()]
param(
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"

$AppName = "goJPEGmini"
$InstallDir = Join-Path $env:LOCALAPPDATA "Programs\$AppName"
$StartMenuDir = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs"
$ShortcutPath = Join-Path $StartMenuDir "$AppName.lnk"
$ExeName = "goJPEGmini.exe"
$SourceDir = Split-Path -Parent $MyInvocation.MyCommand.Path

if ($Uninstall) {
    if (Test-Path $ShortcutPath) {
        Remove-Item -LiteralPath $ShortcutPath -Force
        Write-Host "Removed Start Menu shortcut: $ShortcutPath"
    }
    if (Test-Path $InstallDir) {
        Remove-Item -LiteralPath $InstallDir -Recurse -Force
        Write-Host "Removed application folder: $InstallDir"
    }
    Write-Host "$AppName uninstalled. (Settings in %APPDATA%\goJPEGmini were preserved.)"
    exit 0
}

$SourceExe = Join-Path $SourceDir $ExeName
if (-not (Test-Path $SourceExe)) {
    throw "Could not find $ExeName next to install.ps1 ($SourceDir)."
}

Write-Host "Installing $AppName to $InstallDir ..."
if (Test-Path $InstallDir) {
    Remove-Item -LiteralPath $InstallDir -Recurse -Force
}
New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null

# Copy main executable and documentation
foreach ($item in @($ExeName, "LICENSE", "THIRD_PARTY_NOTICES", "README.md", "icon.ico")) {
    $src = Join-Path $SourceDir $item
    if (Test-Path $src) {
        Copy-Item -LiteralPath $src -Destination (Join-Path $InstallDir $item) -Force
    }
}

# Copy bundled native binaries
$SourceBin = Join-Path $SourceDir "bin\windows-amd64"
if (Test-Path $SourceBin) {
    $DestBin = Join-Path $InstallDir "bin\windows-amd64"
    New-Item -ItemType Directory -Path $DestBin -Force | Out-Null
    Copy-Item -Path (Join-Path $SourceBin "*") -Destination $DestBin -Recurse -Force
} else {
    Write-Warning "Native binary folder 'bin\windows-amd64' was not found in the package."
}

# Create Start Menu shortcut
$TargetExe = Join-Path $InstallDir $ExeName
$WshShell = New-Object -ComObject WScript.Shell
$Shortcut = $WshShell.CreateShortcut($ShortcutPath)
$Shortcut.TargetPath = $TargetExe
$Shortcut.WorkingDirectory = $InstallDir
$IconPath = Join-Path $InstallDir "icon.ico"
if (Test-Path $IconPath) {
    $Shortcut.IconLocation = $IconPath
} else {
    $Shortcut.IconLocation = "$TargetExe,0"
}
$Shortcut.Description = "Perceptual JPEG optimizer"
$Shortcut.Save()

Write-Host ""
Write-Host "Installation complete!"
Write-Host "  App folder: $InstallDir"
Write-Host "  Shortcut:   $ShortcutPath"
Write-Host "You can now launch '$AppName' from the Start Menu."
Write-Host "To uninstall later, run: .\install.ps1 -Uninstall"
