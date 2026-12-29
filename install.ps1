#Requires -Version 5.1
$ErrorActionPreference = "Stop"

$Repo = if ($env:TUNNO_REPO) { $env:TUNNO_REPO } else { "Eilo-Dit/Tunno" }
$InstallDir = if ($env:TUNNO_INSTALL_DIR) { $env:TUNNO_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Tunno\bin" }

# Detect architecture (amd64 / arm64)
$Arch = $null
try {
    $osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
    switch ($osArch) {
        "x64"   { $Arch = "amd64" }
        "arm64" { $Arch = "arm64" }
    }
} catch {
    # Fallback for older .NET runtimes
}
if (-not $Arch) {
    switch ($env:PROCESSOR_ARCHITECTURE.ToUpperInvariant()) {
        "AMD64" { $Arch = "amd64" }
        "ARM64" { $Arch = "arm64" }
        default { throw "Unsupported Windows architecture: $env:PROCESSOR_ARCHITECTURE" }
    }
}

# Resolve release version
if ($env:TUNNO_VERSION) {
    $Version = $env:TUNNO_VERSION.TrimStart("v")
} else {
    $ReleaseUrl = "https://api.github.com/repos/$Repo/releases/latest"
    $Release = Invoke-RestMethod -Uri $ReleaseUrl -Headers @{ "User-Agent" = "Tunno-Installer" }
    if (-not $Release.tag_name) {
        throw "Failed to determine latest version from $ReleaseUrl"
    }
    $Version = $Release.tag_name.TrimStart("v")
}

Write-Host "Installing Tunno v$Version for windows/$Arch..." -ForegroundColor Cyan

$ZipUrl = "https://github.com/$Repo/releases/download/v$Version/tunno_${Version}_windows_${Arch}.zip"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("tunno-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    $ZipPath = Join-Path $TmpDir "tunno.zip"
    Write-Host "Downloading $ZipUrl..."
    Invoke-WebRequest -Uri $ZipUrl -OutFile $ZipPath -UseBasicParsing

    Expand-Archive -Path $ZipPath -DestinationPath $TmpDir -Force

    $SrcCli = Join-Path $TmpDir "tunno.exe"
    $SrcGui = Join-Path $TmpDir "Tunno.exe"
    if (-not (Test-Path $SrcCli) -or -not (Test-Path $SrcGui)) {
        throw "Downloaded archive is missing tunno.exe or Tunno.exe."
    }

    # Stop any running daemon before replacing binaries
    $ExistingCli = Join-Path $InstallDir "tunno.exe"
    if (Test-Path $ExistingCli) {
        try {
            & $ExistingCli daemon stop 2>$null | Out-Null
            Start-Sleep -Milliseconds 500
        } catch {
            # Ignore if daemon is not running
        }
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null

    Copy-Item -Path $SrcCli -Destination (Join-Path $InstallDir "tunno.exe") -Force
    Copy-Item -Path $SrcCli -Destination (Join-Path $InstallDir "tun.exe") -Force
    Copy-Item -Path $SrcGui -Destination (Join-Path $InstallDir "Tunno.exe") -Force
} finally {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}

# Add install directory to User PATH if missing
$UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
$PathEntries = @()
if ($UserPath) {
    $PathEntries = $UserPath.Split(";") | Where-Object { $_ -and $_.Trim() -ne "" }
}
$NormalizedInstall = $InstallDir.TrimEnd("\").ToLowerInvariant()
$AlreadyInPath = $false
foreach ($entry in $PathEntries) {
    if ($entry.TrimEnd("\").ToLowerInvariant() -eq $NormalizedInstall) {
        $AlreadyInPath = $true
        break
    }
}

if (-not $AlreadyInPath) {
    $NewUserPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
    [Environment]::SetEnvironmentVariable("Path", $NewUserPath, "User")
    $env:Path = "$env:Path;$InstallDir"
    Write-Host "Added $InstallDir to User PATH." -ForegroundColor Green
}

Write-Host ""
Write-Host "Tunno v$Version installed to $InstallDir" -ForegroundColor Green
Write-Host "  CLI : tunno.exe, tun.exe"
Write-Host "  GUI : Tunno.exe (double-click ready, no console window)"
Write-Host ""
Write-Host "Quick start:" -ForegroundColor Cyan
Write-Host "  1. Open a new terminal (or run directly in this session): tun ui"
Write-Host "  2. Or launch the desktop app: & `"$InstallDir\Tunno.exe`""
Write-Host "  3. Click 'Connect AI' in the top-right to paste a prompt into any AI agent."
