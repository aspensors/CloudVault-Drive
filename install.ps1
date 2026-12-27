<#
.SYNOPSIS
  CloudVault Drive — interactive installer / updater for Windows.
  Checks installed versions of CloudVault Drive, rclone, WinFsp, and Edge WebView2,
  and asks for explicit permission before downloading, installing, or updating anything.

.PARAMETER InstallDir
  Target directory for CloudVault.exe and deps\ (default: %LOCALAPPDATA%\CloudVaultDrive\app).

.PARAMETER CheckOnly
  Only inspect installed components and available updates without changing anything.

.EXAMPLE
  powershell -NoProfile -ExecutionPolicy Bypass -File .\install.ps1
  powershell -NoProfile -ExecutionPolicy Bypass -File .\install.ps1 -CheckOnly
#>
[CmdletBinding()]
param(
  [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'CloudVaultDrive\app'),
  [switch]$CheckOnly
)

$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Repo = 'aspensors/CloudVault-Drive'
$Headers = @{
  'User-Agent' = 'CloudVaultDrive-Installer'
  'Accept'     = 'application/vnd.github+json'
}

function Write-Step([string]$msg) {
  Write-Host "`n==> $msg" -ForegroundColor Cyan
}

function Confirm-Action([string]$prompt) {
  if ($CheckOnly) { return $false }
  $ans = Read-Host "$prompt [y/N]"
  return ($ans -match '^(y|yes|д|да)$')
}

function Normalize-Version([string]$v) {
  if (-not $v) { return $null }
  if ($v -match 'v?(\d+\.\d+\.\d+(?:\.\d+)?)') { return $Matches[1] }
  return $null
}

function Compare-Ver([string]$a, [string]$b) {
  $va = Normalize-Version $a
  $vb = Normalize-Version $b
  if (-not $va -or -not $vb) { return 0 }
  try {
    $pa = [Version]$va
    $pb = [Version]$vb
    return $pa.CompareTo($pb)
  } catch {
    return 0
  }
}

function Verify-Sha256([string]$filePath, $asset) {
  $actual = (Get-FileHash -Path $filePath -Algorithm SHA256).Hash.ToUpper()
  if ($asset.digest -and $asset.digest -match '^sha256:([0-9a-fA-F]{64})$') {
    $expected = $Matches[1].ToUpper()
    if ($actual -ne $expected) {
      Remove-Item -Force -Path $filePath -ErrorAction SilentlyContinue
      throw "SHA-256 mismatch for $($asset.name)! Expected $expected, got $actual"
    }
    Write-Host "  [OK] SHA-256 verified: $actual" -ForegroundColor Green
  } else {
    Write-Host "  [INFO] No digest published for $($asset.name) (SHA-256: $actual)" -ForegroundColor Yellow
  }
}

Write-Host '=================================================' -ForegroundColor Cyan
Write-Host '  CloudVault Drive — Installer & Dependency Check' -ForegroundColor Cyan
Write-Host "  Install folder: $InstallDir"
if ($CheckOnly) {
  Write-Host '  Mode: CHECK ONLY (no changes will be made)' -ForegroundColor Yellow
}
Write-Host '=================================================' -ForegroundColor Cyan

# --- 1. Check Microsoft Edge WebView2 Runtime ---
Write-Step 'Checking Microsoft Edge WebView2 Runtime (for standalone window)'
$wv2Keys = @(
  'HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}',
  'HKCU:\Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
)
$wv2Ver = $null
foreach ($k in $wv2Keys) {
  $p = Get-ItemProperty -Path $k -ErrorAction SilentlyContinue
  if ($p -and $p.pv -and $p.pv -ne '0.0.0.0') { $wv2Ver = $p.pv; break }
}
if ($wv2Ver) {
  Write-Host "  [OK] WebView2 Runtime installed: v$wv2Ver" -ForegroundColor Green
} else {
  Write-Host '  [MISSING] WebView2 Runtime not found (app will fall back to browser unless installed).' -ForegroundColor Yellow
  if (Confirm-Action 'Install Microsoft Edge WebView2 Runtime via winget?') {
    if (Get-Command winget -ErrorAction SilentlyContinue) {
      & winget install --id Microsoft.EdgeWebView2Runtime --exact --accept-package-agreements --accept-source-agreements
    } else {
      Write-Host '  winget not found. Download manually: https://developer.microsoft.com/en-us/microsoft-edge/webview2/' -ForegroundColor Yellow
    }
  }
}

# --- 2. Check / install / update CloudVault Drive ---
Write-Step 'Checking CloudVault Drive release on GitHub'
$depsDir = Join-Path $InstallDir 'deps'
$cvExe = Join-Path $InstallDir 'CloudVault.exe'
$verFile = Join-Path $InstallDir '.cloudvault-version'
$localCvVer = $null
if ((Test-Path $cvExe) -and (Test-Path $verFile)) {
  $localCvVer = (Get-Content $verFile -ErrorAction SilentlyContinue | Select-Object -First 1).Trim()
}

$cvRel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $Headers
$cvLatestTag = $cvRel.tag_name
$cvAsset = $cvRel.assets | Where-Object { $_.name -eq 'CloudVault.exe' } | Select-Object -First 1
if (-not $cvAsset) { throw "Asset CloudVault.exe not found in release $cvLatestTag" }

$needCv = $false
if (-not (Test-Path $cvExe)) {
  Write-Host "  [MISSING] CloudVault.exe is not installed in $InstallDir. Latest: $cvLatestTag" -ForegroundColor Yellow
  $needCv = Confirm-Action "Download and install CloudVault Drive $cvLatestTag?"
} elseif ($localCvVer -and (Compare-Ver $localCvVer $cvLatestTag) -ge 0) {
  Write-Host "  [OK] CloudVault Drive is up to date ($localCvVer)." -ForegroundColor Green
} else {
  $curLabel = if ($localCvVer) { $localCvVer } else { 'unknown version' }
  Write-Host "  [UPDATE] CloudVault Drive: $curLabel -> $cvLatestTag" -ForegroundColor Yellow
  $needCv = Confirm-Action "Update CloudVault Drive to $cvLatestTag?"
}

if ($needCv) {
  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  $running = Get-Process -Name 'CloudVault','cloudvault' -ErrorAction SilentlyContinue
  if ($running) {
    Write-Host '  Note: CloudVault appears to be running. Close it before overwriting if prompted.' -ForegroundColor Yellow
    if (Confirm-Action 'Stop running CloudVault/rclone processes to update?') {
      Stop-Process -Name 'CloudVault','cloudvault','rclone' -Force -ErrorAction SilentlyContinue
      Start-Sleep -Seconds 1
    }
  }
  $tmpExe = "$cvExe.download"
  Write-Host "  Downloading $($cvAsset.name) ($cvLatestTag)..."
  Invoke-WebRequest -Uri $cvAsset.browser_download_url -OutFile $tmpExe -UseBasicParsing
  Verify-Sha256 $tmpExe $cvAsset
  Move-Item -Path $tmpExe -Destination $cvExe -Force
  Set-Content -Path $verFile -Value $cvLatestTag -Encoding ASCII
  Write-Host "  [DONE] Installed $cvExe ($cvLatestTag)" -ForegroundColor Green
}

# --- 3. Check / install / update rclone ---
Write-Step 'Checking rclone (mounts Telegram WebDAV as a Windows drive letter)'
$localRclone = Join-Path $depsDir 'rclone.exe'
$systemRclone = (Get-Command rclone -ErrorAction SilentlyContinue).Source
$activeRclone = if (Test-Path $localRclone) { $localRclone } elseif ($systemRclone) { $systemRclone } else { $null }
$localRcVer = $null
if ($activeRclone) {
  $verLine = (& $activeRclone version 2>$null | Select-Object -First 1)
  $localRcVer = Normalize-Version $verLine
}

$rcRel = Invoke-RestMethod -Uri 'https://api.github.com/repos/rclone/rclone/releases/latest' -Headers $Headers
$rcLatestTag = $rcRel.tag_name
$rcAsset = $rcRel.assets | Where-Object { $_.name -match '^rclone-.*-windows-amd64\.zip$' } | Select-Object -First 1

$needRc = $false
if (-not $activeRclone) {
  Write-Host "  [MISSING] rclone not found (checked deps\rclone.exe and PATH). Latest: $rcLatestTag" -ForegroundColor Yellow
  $needRc = Confirm-Action "Download rclone $rcLatestTag into $depsDir?"
} elseif ($localRcVer -and (Compare-Ver $localRcVer $rcLatestTag) -lt 0) {
  Write-Host "  [UPDATE] rclone: v$localRcVer -> $rcLatestTag ($activeRclone)" -ForegroundColor Yellow
  $needRc = Confirm-Action "Download updated rclone $rcLatestTag into $depsDir?"
} else {
  $shown = if ($localRcVer) { "v$localRcVer" } else { 'installed' }
  Write-Host "  [OK] rclone $shown ($activeRclone)" -ForegroundColor Green
}

if ($needRc -and $rcAsset) {
  New-Item -ItemType Directory -Force -Path $depsDir | Out-Null
  $tmpZip = Join-Path $env:TEMP $rcAsset.name
  $tmpDir = Join-Path $env:TEMP 'cloudvault-rclone-extract'
  Write-Host "  Downloading $($rcAsset.name)..."
  Invoke-WebRequest -Uri $rcAsset.browser_download_url -OutFile $tmpZip -UseBasicParsing
  Verify-Sha256 $tmpZip $rcAsset
  if (Test-Path $tmpDir) { Remove-Item -Recurse -Force $tmpDir }
  Expand-Archive -Path $tmpZip -DestinationPath $tmpDir -Force
  $exe = Get-ChildItem -Path $tmpDir -Recurse -Filter 'rclone.exe' | Select-Object -First 1
  $lic = Get-ChildItem -Path $tmpDir -Recurse -Filter 'COPYING' | Select-Object -First 1
  Copy-Item -Path $exe.FullName -Destination $localRclone -Force
  if ($lic) { Copy-Item -Path $lic.FullName -Destination (Join-Path $depsDir 'LICENSE-rclone.txt') -Force }
  Remove-Item -Force -Path $tmpZip -ErrorAction SilentlyContinue
  Remove-Item -Recurse -Force -Path $tmpDir -ErrorAction SilentlyContinue
  Write-Host "  [DONE] Installed $localRclone ($rcLatestTag)" -ForegroundColor Green
}

# --- 4. Check / install / update WinFsp ---
Write-Step 'Checking WinFsp (required on Windows for files > 50 MB)'
$winfspDll = @('C:\Program Files (x86)\WinFsp\bin\winfsp-x64.dll', 'C:\Program Files\WinFsp\bin\winfsp-x64.dll') |
  Where-Object { Test-Path $_ } | Select-Object -First 1
$localWfVer = $null
if ($winfspDll) {
  $reg = Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*' -ErrorAction SilentlyContinue |
    Where-Object { $_.DisplayName -like '*WinFsp*' } | Select-Object -First 1
  if ($reg) { $localWfVer = Normalize-Version $reg.DisplayVersion }
}

$wfRel = Invoke-RestMethod -Uri 'https://api.github.com/repos/winfsp/winfsp/releases/latest' -Headers $Headers
$wfLatestTag = $wfRel.tag_name
$wfAsset = $wfRel.assets | Where-Object { $_.name -match '^winfsp-.*\.msi$' } | Select-Object -First 1
$wfLatestVer = if ($wfAsset) { Normalize-Version $wfAsset.name } else { Normalize-Version $wfLatestTag }

$needWf = $false
if (-not $winfspDll) {
  Write-Host "  [MISSING] WinFsp is not installed. Latest: $wfLatestTag ($($wfAsset.name))" -ForegroundColor Yellow
  $needWf = Confirm-Action "Download and install WinFsp $wfLatestTag (may ask for Administrator permission)?"
} elseif ($localWfVer -and $wfLatestVer -and (Compare-Ver $localWfVer $wfLatestVer) -lt 0) {
  Write-Host "  [UPDATE] WinFsp: v$localWfVer -> v$wfLatestVer" -ForegroundColor Yellow
  $needWf = Confirm-Action "Download and update WinFsp to v$wfLatestVer?"
} else {
  $shown = if ($localWfVer) { "v$localWfVer" } else { 'installed' }
  Write-Host "  [OK] WinFsp $shown" -ForegroundColor Green
}

if ($needWf -and $wfAsset) {
  New-Item -ItemType Directory -Force -Path $depsDir | Out-Null
  $msiPath = Join-Path $depsDir 'winfsp.msi'
  Write-Host "  Downloading $($wfAsset.name)..."
  Invoke-WebRequest -Uri $wfAsset.browser_download_url -OutFile $msiPath -UseBasicParsing
  Verify-Sha256 $msiPath $wfAsset
  if (Get-Command winget -ErrorAction SilentlyContinue) {
    Write-Host '  Installing WinFsp via winget...'
    & winget install --id WinFsp.WinFsp --exact --accept-package-agreements --accept-source-agreements
  } else {
    Write-Host '  Running WinFsp MSI installer...'
    Start-Process -FilePath 'msiexec.exe' -ArgumentList @('/i', "`"$msiPath`"", '/passive', '/norestart') -Wait
  }
  if ((Test-Path 'C:\Program Files (x86)\WinFsp\bin\winfsp-x64.dll') -or (Test-Path 'C:\Program Files\WinFsp\bin\winfsp-x64.dll')) {
    Write-Host '  [DONE] WinFsp installed.' -ForegroundColor Green
  } else {
    Write-Host "  [WARN] WinFsp DLL not detected yet. You can run $msiPath manually as Administrator." -ForegroundColor Yellow
  }
}

Write-Host "`n=================================================" -ForegroundColor Cyan
Write-Host '  Summary' -ForegroundColor Cyan
Write-Host "  App location : $cvExe"
Write-Host "  Next step    : Launch CloudVault.exe, enter api_id/api_hash from https://my.telegram.org, and scan QR code."
Write-Host '=================================================' -ForegroundColor Cyan

if (-not $CheckOnly -and (Test-Path $cvExe)) {
  if (Confirm-Action 'Launch CloudVault Drive now?') {
    Start-Process -FilePath $cvExe -WorkingDirectory $InstallDir
  }
}
