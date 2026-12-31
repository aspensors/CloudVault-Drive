<#
.SYNOPSIS
  CloudVault Drive — auto-updater & interactive dependency installer for Windows.
  Automatically installs/updates CloudVault.exe (SHA-256 verified) and cleans up
  obsolete/temporary files in the install folder while preserving .env, Telegram
  session/config, index, and portable data. Asks [y/N] before installing/updating
  system dependencies (WebView2, rclone, WinFsp).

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

function Get-ProtectedDirReason([string]$dirPath) {
  if (-not $dirPath) { return $null }
  try {
    $full = [System.IO.Path]::GetFullPath($dirPath)
  } catch {
    return "'$dirPath' is not a valid path"
  }
  $norm = $full.TrimEnd('\')
  $root = [System.IO.Path]::GetPathRoot($full)
  if ($root -and $norm.ToLowerInvariant() -eq $root.TrimEnd('\').ToLowerInvariant()) {
    return "'$full' is a drive root"
  }
  $knownUserFolders = @(
    $env:USERPROFILE,
    $env:LOCALAPPDATA,
    $env:APPDATA,
    $env:TEMP,
    $env:ProgramFiles,
    ${env:ProgramFiles(x86)},
    [Environment]::GetFolderPath('Desktop'),
    [Environment]::GetFolderPath('MyDocuments'),
    [Environment]::GetFolderPath('MyPictures'),
    [Environment]::GetFolderPath('MyMusic'),
    [Environment]::GetFolderPath('MyVideos'),
    $(if ($env:USERPROFILE) { Join-Path $env:USERPROFILE 'Desktop' }),
    $(if ($env:USERPROFILE) { Join-Path $env:USERPROFILE 'Documents' }),
    $(if ($env:USERPROFILE) { Join-Path $env:USERPROFILE 'Pictures' }),
    $(if ($env:USERPROFILE) { Join-Path $env:USERPROFILE 'Music' }),
    $(if ($env:USERPROFILE) { Join-Path $env:USERPROFILE 'Videos' }),
    $(if ($env:USERPROFILE) { Join-Path $env:USERPROFILE 'Downloads' })
  ) | Where-Object { $_ } | ForEach-Object { ([System.IO.Path]::GetFullPath($_)).TrimEnd('\').ToLowerInvariant() }
  if ($knownUserFolders -contains $norm.ToLowerInvariant()) {
    return "'$full' is a protected user/system folder"
  }
  if ((Test-Path -LiteralPath (Join-Path $full '.git')) -or (Test-Path -LiteralPath (Join-Path $full 'go.mod'))) {
    return "'$full' is a source repository (.git / go.mod)"
  }
  return $null
}

function Resolve-UserInstallPath([string]$raw, [string]$defaultPath) {
  $val = if ($null -eq $raw) { '' } else { $raw.Trim() }
  if ($val.Length -ge 2) {
    if (($val.StartsWith('"') -and $val.EndsWith('"')) -or ($val.StartsWith("'") -and $val.EndsWith("'"))) {
      $val = $val.Substring(1, $val.Length - 2).Trim()
    }
  }
  if (-not $val) {
    return ([System.IO.Path]::GetFullPath($defaultPath)).TrimEnd('\')
  }
  if ($val -eq '~') {
    $val = $env:USERPROFILE
  } elseif ($val -like '~/*' -or $val -like '~\*') {
    $val = Join-Path $env:USERPROFILE $val.Substring(2)
  }
  $val = [Environment]::ExpandEnvironmentVariables($val)
  $full = [System.IO.Path]::GetFullPath($val)
  $root = [System.IO.Path]::GetPathRoot($full)
  if ($root -and $full.TrimEnd('\').ToLowerInvariant() -eq $root.TrimEnd('\').ToLowerInvariant()) {
    return $root
  }
  return $full.TrimEnd('\')
}

function Select-InstallDir([string]$defaultDir) {
  $normDefault = ([System.IO.Path]::GetFullPath($defaultDir)).TrimEnd('\')
  Write-Host "Default install folder: $normDefault" -ForegroundColor Cyan
  while ($true) {
    $entered = Read-Host 'Install folder (press Enter for default)'
    if ($null -eq $entered) { return $normDefault }
    try {
      $candidate = Resolve-UserInstallPath $entered $normDefault
    } catch {
      Write-Host "  [WARN] Invalid path: $($_.Exception.Message). Please try again." -ForegroundColor Yellow
      continue
    }
    $reason = Get-ProtectedDirReason $candidate
    if ($reason) {
      Write-Host "  [WARN] $reason — please choose a dedicated subfolder (e.g. D:\Apps\CloudVault)." -ForegroundColor Yellow
      continue
    }
    if (-not (Test-Path -LiteralPath $candidate)) {
      Write-Host "  [INFO] Folder will be created: $candidate" -ForegroundColor Yellow
    }
    Write-Host "Install folder: $candidate"
    if ($candidate.ToLowerInvariant() -ne $normDefault.ToLowerInvariant()) {
      $cont = Read-Host 'Continue? [Y/n]'
      if ($cont -match '^(n|no|н|нет)$') { continue }
    }
    return $candidate
  }
}

if ((-not $PSBoundParameters.ContainsKey('InstallDir')) -and (-not $CheckOnly) -and (-not [Console]::IsInputRedirected)) {
  $InstallDir = Select-InstallDir $InstallDir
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
  Write-Host "  [INSTALL] CloudVault.exe is not installed in $InstallDir. Latest: $cvLatestTag" -ForegroundColor Yellow
  $needCv = (-not $CheckOnly)
} elseif ($localCvVer -and (Compare-Ver $localCvVer $cvLatestTag) -ge 0) {
  Write-Host "  [OK] CloudVault Drive is up to date ($localCvVer)." -ForegroundColor Green
} else {
  $curLabel = if ($localCvVer) { $localCvVer } else { 'unknown version' }
  Write-Host "  [UPDATE] Auto-updating CloudVault Drive: $curLabel -> $cvLatestTag" -ForegroundColor Yellow
  $needCv = (-not $CheckOnly)
}

function Stop-ScopedProcesses([string]$baseDir, [string[]]$exeNames) {
  if (-not (Test-Path -LiteralPath $baseDir)) { return }
  $prefix = (Resolve-Path -LiteralPath $baseDir).Path.TrimEnd('\') + '\'
  $nameSet = @{}
  foreach ($n in $exeNames) { $nameSet[$n.ToLowerInvariant()] = $true }
  $procs = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    $_.ExecutablePath -and
    $nameSet.ContainsKey($_.Name.ToLowerInvariant()) -and
    $_.ExecutablePath.StartsWith($prefix, [System.StringComparison]::OrdinalIgnoreCase)
  }
  if ($procs) {
    foreach ($p in $procs) {
      Write-Host "  Stopping $($p.Name) (PID $($p.ProcessId)) inside $baseDir..." -ForegroundColor Yellow
      Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue
    }
    Start-Sleep -Milliseconds 800
  }
}

if ($needCv) {
  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  # Only stop CloudVault (and rclone launched from this install folder) — never kill unrelated rclone processes.
  Stop-ScopedProcesses $InstallDir @('CloudVault.exe', 'cloudvault.exe', 'rclone.exe')
  $tmpExe = "$cvExe.download"
  Write-Host "  Downloading $($cvAsset.name) ($cvLatestTag)..."
  Invoke-WebRequest -Uri $cvAsset.browser_download_url -OutFile $tmpExe -UseBasicParsing
  Verify-Sha256 $tmpExe $cvAsset
  Move-Item -Path $tmpExe -Destination $cvExe -Force
  Set-Content -Path $verFile -Value $cvLatestTag -Encoding ASCII
  Write-Host "  [DONE] Updated $cvExe ($cvLatestTag)" -ForegroundColor Green
}

# --- 3. Check / install / update rclone ---
Write-Step 'Checking rclone (mounts Telegram WebDAV as a Windows drive letter)'
$localRclone = Join-Path $depsDir 'rclone.exe'
$systemRclone = (Get-Command rclone -ErrorAction SilentlyContinue).Source
$activeRclone = if (Test-Path $localRclone) { $localRclone } elseif ($systemRclone) { $systemRclone } else { $null }
$localRcVer = $null
if ($activeRclone) {
  try {
    $verLine = (& $activeRclone version 2>$null | Select-Object -First 1)
    $localRcVer = Normalize-Version $verLine
  } catch {
    $localRcVer = $null
  }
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
  Stop-ScopedProcesses $depsDir @('rclone.exe')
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
    Remove-Item -Force -Path $msiPath -ErrorAction SilentlyContinue
  } else {
    Write-Host "  [WARN] WinFsp DLL not detected yet. You can run $msiPath manually as Administrator." -ForegroundColor Yellow
  }
}

# --- 5. Clean up obsolete/unnecessary files while keeping essentials (.env, Telegram data, binaries) ---
Write-Step 'Cleaning up obsolete/temporary files (preserving .env, Telegram session, config & index)'
$winfspReady = [bool]((Test-Path 'C:\Program Files (x86)\WinFsp\bin\winfsp-x64.dll') -or (Test-Path 'C:\Program Files\WinFsp\bin\winfsp-x64.dll'))
$removedCount = 0
$seenRemove = @{}

function Remove-OrReport([string]$targetPath) {
  if (-not (Test-Path -LiteralPath $targetPath)) { return }
  $key = $targetPath.ToLowerInvariant()
  if ($seenRemove.ContainsKey($key)) { return }
  $seenRemove[$key] = $true
  if ($CheckOnly) {
    Write-Host "  [WOULD REMOVE] $targetPath" -ForegroundColor Yellow
  } else {
    Remove-Item -LiteralPath $targetPath -Recurse -Force -ErrorAction SilentlyContinue
    if (-not (Test-Path -LiteralPath $targetPath)) {
      Write-Host "  [REMOVED] $targetPath" -ForegroundColor DarkGray
      $script:removedCount++
    }
  }
}

if (Test-Path -LiteralPath $InstallDir) {
  $resolvedDir = (Resolve-Path -LiteralPath $InstallDir).Path.TrimEnd('\')
  $protectedReason = Get-ProtectedDirReason $resolvedDir

  # Always auto-remove known CloudVault temporary leftovers (safe even in a source repo or shared folder).
  Get-ChildItem -LiteralPath $resolvedDir -Force -File -ErrorAction SilentlyContinue |
    Where-Object { $_.Name -match '(\.exe~|\.download|\.tmp|\.old)$' } |
    ForEach-Object { Remove-OrReport $_.FullName }
  if ($winfspReady) {
    Remove-OrReport (Join-Path $depsDir 'winfsp.msi')
  }

  # Never auto-delete unknown files; skip protected/repo dirs and ask [y/N] in any other folder.
  if ($protectedReason) {
    Write-Host "  [SKIP] $protectedReason — only temp leftovers were cleaned." -ForegroundColor Yellow
  } else {
    $keepRoot = @('cloudvault.exe', '.cloudvault-version', '.env', 'portable', 'cloudvault-data', 'deps')
    $extraItems = @()
    Get-ChildItem -LiteralPath $resolvedDir -Force -ErrorAction SilentlyContinue |
      Where-Object {
        ($keepRoot -notcontains $_.Name.ToLowerInvariant()) -and
        ($_.Name -notmatch '(\.exe~|\.download|\.tmp|\.old)$')
      } |
      ForEach-Object { $extraItems += $_.FullName }

    if (Test-Path -LiteralPath $depsDir) {
      $keepDeps = @('rclone.exe', 'license-rclone.txt', 'winfsp.msi')
      Get-ChildItem -LiteralPath $depsDir -Force -ErrorAction SilentlyContinue |
        Where-Object { $keepDeps -notcontains $_.Name.ToLowerInvariant() } |
        ForEach-Object { $extraItems += $_.FullName }
    }

    if ($extraItems.Count -gt 0) {
      Write-Host '  Found extra file(s) outside the CloudVault allowlist:' -ForegroundColor Yellow
      foreach ($item in $extraItems) {
        Write-Host "    [EXTRA] $item" -ForegroundColor Yellow
      }
      if ($CheckOnly) {
        Write-Host '  [INFO] Run without -CheckOnly to review and optionally remove these items.' -ForegroundColor Yellow
      } elseif (Confirm-Action "Remove these $($extraItems.Count) extra item(s) from $resolvedDir?") {
        foreach ($item in $extraItems) { Remove-OrReport $item }
      } else {
        Write-Host '  [KEPT] Extra items left untouched.' -ForegroundColor Green
      }
    }
  }
}

# Clean only stale temp files inside app data dir (never touch config.json*, local-key.bin, index*.json, webview2).
$dataDir = if (Test-Path (Join-Path $InstallDir 'CloudVault-data')) {
  Join-Path $InstallDir 'CloudVault-data'
} elseif (Test-Path (Join-Path $InstallDir 'portable')) {
  Join-Path $InstallDir 'CloudVault-data'
} else {
  Join-Path $env:APPDATA 'CloudVaultDrive'
}
$rcloneTmp = Join-Path $dataDir 'rclone-cache\tmp'
if (Test-Path -LiteralPath $rcloneTmp) {
  Get-ChildItem -LiteralPath $rcloneTmp -Force -ErrorAction SilentlyContinue |
    ForEach-Object { Remove-OrReport $_.FullName }
}
if (-not $CheckOnly) {
  Write-Host "  [OK] Cleanup finished ($removedCount item(s) removed). Preserved .env, config, Telegram session & index." -ForegroundColor Green
}

Write-Host "`n=================================================" -ForegroundColor Cyan
Write-Host '  Summary' -ForegroundColor Cyan
Write-Host "  App location : $cvExe"
Write-Host "  User data    : $dataDir (preserved)"
Write-Host "  Next step    : Launch CloudVault.exe, enter api_id/api_hash from https://my.telegram.org, and scan QR code."
Write-Host '=================================================' -ForegroundColor Cyan

if (-not $CheckOnly -and (Test-Path $cvExe)) {
  if (Confirm-Action 'Launch CloudVault Drive now?') {
    Start-Process -FilePath $cvExe -WorkingDirectory $InstallDir
  }
}
