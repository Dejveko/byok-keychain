$ErrorActionPreference = "Stop"

$Repo = "Dejveko/byok-keychain"
$AppName = "BYOK Keychain"
$AssetName = "BYOK-Keychain-windows-x64.exe"
$ExeName = "BYOK Keychain.exe"
$ScriptPath = $PSCommandPath

Write-Host "==========================================" -ForegroundColor Cyan
Write-Host "  $AppName - Windows Setup Wizard" -ForegroundColor Cyan
Write-Host "==========================================" -ForegroundColor Cyan
Write-Host ""

# 1. Check Microsoft Edge WebView2 Runtime
Write-Host "[1/4] Checking WebView2 Runtime..."
$wv2Keys = @(
    "HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
    "HKLM:\SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
    "HKCU:\SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
)
$hasWebView2 = $false
foreach ($k in $wv2Keys) {
    if (Test-Path $k) {
        $ver = (Get-ItemProperty $k -ErrorAction SilentlyContinue).pv
        if ($ver) { $hasWebView2 = $true; break }
    }
}

if (-not $hasWebView2) {
    Write-Host "WebView2 Runtime not detected." -ForegroundColor Yellow
    if (Get-Command winget -ErrorAction SilentlyContinue) {
        $instWv2 = Read-Host "Install Microsoft Edge WebView2 Runtime via winget? [Y/n]"
        if ($instWv2 -notmatch "^[nN]") {
            winget install --id Microsoft.EdgeWebView2Runtime --silent --accept-package-agreements --accept-source-agreements
        }
    } else {
        Write-Host "Please install WebView2 Runtime from https://developer.microsoft.com/en-us/microsoft-edge/webview2/" -ForegroundColor Yellow
    }
} else {
    Write-Host "WebView2 Runtime is installed." -ForegroundColor Green
}
Write-Host ""

# 2. Interactive prompts
$DefaultDir = Join-Path $env:LOCALAPPDATA "Programs\BYOK Keychain"
$InstallDir = Read-Host "Install directory [$DefaultDir]"
if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    $InstallDir = $DefaultDir
}

$ShortcutAns = Read-Host "Create a Desktop shortcut? [Y/n]"
$CreateDesktop = ($ShortcutAns -notmatch "^[nN]")
Write-Host ""

# 3. Download latest release binary
Write-Host "[2/4] Finding latest release on GitHub ($Repo)..."
$DownloadUrl = $null
try {
    $Release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "byok-keychain-installer" }
    $Asset = $Release.assets | Where-Object { $_.name -eq $AssetName } | Select-Object -First 1
    if ($Asset) {
        $DownloadUrl = $Asset.browser_download_url
    }
} catch {
    # Fallback below
}
if (-not $DownloadUrl) {
    $DownloadUrl = "https://github.com/$Repo/releases/latest/download/$AssetName"
}

Write-Host "[3/4] Downloading $AssetName..."
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$TargetExe = Join-Path $InstallDir $ExeName
$TempExe = Join-Path $env:TEMP "byok-keychain-download.exe"

Invoke-WebRequest -Uri $DownloadUrl -OutFile $TempExe -UseBasicParsing
Move-Item -Path $TempExe -Destination $TargetExe -Force

# 4. Create Start Menu & optional Desktop shortcut
Write-Host "[4/4] Creating shortcuts..."
$WshShell = New-Object -ComObject WScript.Shell

$StartMenuDir = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs"
$StartShortcut = $WshShell.CreateShortcut((Join-Path $StartMenuDir "BYOK Keychain.lnk"))
$StartShortcut.TargetPath = $TargetExe
$StartShortcut.WorkingDirectory = $InstallDir
$StartShortcut.IconLocation = "$TargetExe,0"
$StartShortcut.Save()

if ($CreateDesktop) {
    $DesktopDir = [Environment]::GetFolderPath("Desktop")
    $DesktopShortcut = $WshShell.CreateShortcut((Join-Path $DesktopDir "BYOK Keychain.lnk"))
    $DesktopShortcut.TargetPath = $TargetExe
    $DesktopShortcut.WorkingDirectory = $InstallDir
    $DesktopShortcut.IconLocation = "$TargetExe,0"
    $DesktopShortcut.Save()
    Write-Host "Desktop shortcut created."
}

Write-Host ""
Write-Host "Installed $AppName to: $TargetExe" -ForegroundColor Green

# Remove wizard script after installation
if ($ScriptPath -and (Test-Path $ScriptPath)) {
    try {
        Remove-Item -Path $ScriptPath -Force
        Write-Host "Removed installer wizard ($ScriptPath)."
    } catch {
        # Ignore if locked
    }
}

Write-Host "Done!" -ForegroundColor Green
