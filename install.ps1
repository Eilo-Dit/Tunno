#Requires -Version 5.1
$ErrorActionPreference = "Stop"

# Ensure TLS 1.2 (and 1.3 if available) on Windows PowerShell 5.1
try {
    $tls = [Net.SecurityProtocolType]::Tls12
    if ([Enum]::GetNames([Net.SecurityProtocolType]) -contains "Tls13") {
        $tls = $tls -bor [Net.SecurityProtocolType]::Tls13
    }
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor $tls
} catch {
    # PowerShell 7+ / modern .NET handles TLS negotiation via OS defaults
}

$Repo = if ($env:TUNNO_REPO) { $env:TUNNO_REPO } else { "Eilo-Dit/Tunno" }
$InstallDir = if ($env:TUNNO_INSTALL_DIR) { $env:TUNNO_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "Tunno\bin" }

function Test-InteractiveConsole {
    try {
        return (-not [Console]::IsOutputRedirected) -and (-not [Console]::IsErrorRedirected)
    } catch {
        return $false
    }
}

function Format-Bytes {
    param([double]$Bytes)
    if ($Bytes -ge 1GB) { return ("{0:N2} GB" -f ($Bytes / 1GB)) }
    if ($Bytes -ge 1MB) { return ("{0:N1} MB" -f ($Bytes / 1MB)) }
    if ($Bytes -ge 1KB) { return ("{0:N0} KB" -f ($Bytes / 1KB)) }
    return ("{0:N0} B" -f $Bytes)
}

function Resolve-LatestVersion {
    param([string]$Repository)

    # 1. Try GitHub API first
    $apiUrl = "https://api.github.com/repos/$Repository/releases/latest"
    try {
        $release = Invoke-RestMethod -Uri $apiUrl -Headers @{ "User-Agent" = "Tunno-Installer" } -TimeoutSec 15
        if ($release -and $release.tag_name) {
            return $release.tag_name.TrimStart("v")
        }
    } catch {
        # Fall through to redirect resolution (handles GitHub API rate limits on shared IPs)
    }

    # 2. Fallback: follow /releases/latest HTTP redirect -> /releases/tag/vX.Y.Z
    $latestPage = "https://github.com/$Repository/releases/latest"
    $resp = $null
    try {
        $req = [System.Net.HttpWebRequest]::Create($latestPage)
        $req.UserAgent = "Tunno-Installer"
        $req.AllowAutoRedirect = $true
        $req.Timeout = 15000
        if ($req.Proxy) { $req.Proxy.Credentials = [System.Net.CredentialCache]::DefaultNetworkCredentials }
        $resp = $req.GetResponse()
        $finalUri = $resp.ResponseUri.AbsoluteUri
        if ($finalUri -match "/releases/tag/v?([^/?#]+)") {
            return $Matches[1]
        }
    } finally {
        if ($resp) { $resp.Close() }
    }

    throw "Failed to determine latest version from GitHub releases ($Repository)."
}

function Download-WithDotNetProgress {
    param(
        [string]$Url,
        [string]$OutFile,
        [bool]$Interactive
    )

    $resp = $null
    $inStream = $null
    $outStream = $null
    try {
        $req = [System.Net.HttpWebRequest]::Create($Url)
        $req.UserAgent = "Tunno-Installer"
        $req.AllowAutoRedirect = $true
        $req.Timeout = 30000
        $req.ReadWriteTimeout = 30000
        if ($req.Proxy) { $req.Proxy.Credentials = [System.Net.CredentialCache]::DefaultNetworkCredentials }
        $resp = $req.GetResponse()
        $totalBytes = [long]$resp.ContentLength
        $inStream = $resp.GetResponseStream()
        $outStream = [System.IO.File]::Create($OutFile)

        $buffer = New-Object byte[] 65536
        [long]$downloaded = 0
        $sw = [System.Diagnostics.Stopwatch]::StartNew()
        $lastRenderMs = -1000
        $barWidth = 28

        while ($true) {
            $read = $inStream.Read($buffer, 0, $buffer.Length)
            if ($read -le 0) { break }
            $outStream.Write($buffer, 0, $read)
            $downloaded += $read

            $elapsedMs = $sw.ElapsedMilliseconds
            if ($Interactive -and (($elapsedMs - $lastRenderMs) -ge 120)) {
                $lastRenderMs = $elapsedMs
                $sec = [Math]::Max($sw.Elapsed.TotalSeconds, 0.05)
                $speed = Format-Bytes ($downloaded / $sec)
                if ($totalBytes -gt 0) {
                    $pct = [Math]::Min(100.0, ($downloaded * 100.0) / $totalBytes)
                    $filled = [int][Math]::Floor(($pct / 100.0) * $barWidth)
                    $bar = ("#" * $filled) + ("-" * ($barWidth - $filled))
                    $line = "`r  [{0}] {1,5:N1}%  {2} / {3}  ({4}/s)   " -f $bar, $pct, (Format-Bytes $downloaded), (Format-Bytes $totalBytes), $speed
                } else {
                    $line = "`r  Downloaded {0}  ({1}/s)   " -f (Format-Bytes $downloaded), $speed
                }
                Write-Host -NoNewline $line
            }
        }

        $outStream.Flush()
        $sw.Stop()

        if ($Interactive) {
            $sec = [Math]::Max($sw.Elapsed.TotalSeconds, 0.05)
            $speed = Format-Bytes ($downloaded / $sec)
            if ($totalBytes -gt 0) {
                $bar = "#" * $barWidth
                $line = "`r  [{0}] 100.0%  {1} / {2}  ({3}/s)   " -f $bar, (Format-Bytes $downloaded), (Format-Bytes $totalBytes), $speed
            } else {
                $line = "`r  Downloaded {0}  ({1}/s)   " -f (Format-Bytes $downloaded), $speed
            }
            Write-Host $line
        }
    } finally {
        if ($outStream) { $outStream.Dispose() }
        if ($inStream) { $inStream.Dispose() }
        if ($resp) { $resp.Close() }
    }
}

function Download-FileWithProgress {
    param(
        [string]$Url,
        [string]$OutFile
    )

    $interactive = Test-InteractiveConsole

    # Tier 1: Built-in curl.exe (Win10 1803+ / Win11) — fast with native single-line progress bar
    $curlExe = Get-Command "curl.exe" -CommandType Application -ErrorAction SilentlyContinue
    if ($curlExe) {
        $curlArgs = @("-fL", "--retry", "3", "--retry-delay", "1")
        if ($interactive) {
            $curlArgs += "--progress-bar"
        } else {
            $curlArgs += "-sS"
        }
        $curlArgs += @("-o", $OutFile, $Url)

        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            & $curlExe.Source @curlArgs
            $exitCode = $LASTEXITCODE
        } finally {
            $ErrorActionPreference = $prevEap
        }

        if ($exitCode -eq 0 -and (Test-Path $OutFile) -and ((Get-Item $OutFile).Length -gt 0)) {
            return
        }
        Remove-Item -Path $OutFile -Force -ErrorAction SilentlyContinue
        Write-Host "curl.exe failed (exit $exitCode), falling back to .NET downloader..." -ForegroundColor Yellow
    }

    # Tier 2: Streaming .NET HttpWebRequest (supports Windows system/PAC proxy & throttled progress)
    try {
        Download-WithDotNetProgress -Url $Url -OutFile $OutFile -Interactive $interactive
        if ((Test-Path $OutFile) -and ((Get-Item $OutFile).Length -gt 0)) {
            return
        }
    } catch {
        Remove-Item -Path $OutFile -Force -ErrorAction SilentlyContinue
        Write-Host "Streaming download failed ($($_.Exception.Message)), falling back to Invoke-WebRequest..." -ForegroundColor Yellow
    }

    # Tier 3: Final fallback to Invoke-WebRequest
    $iwrParams = @{
        Uri     = $Url
        OutFile = $OutFile
        Headers = @{ "User-Agent" = "Tunno-Installer" }
    }
    if ((Get-Command Invoke-WebRequest).Parameters.ContainsKey("UseBasicParsing")) {
        $iwrParams["UseBasicParsing"] = $true
    }
    Invoke-WebRequest @iwrParams
    if (-not (Test-Path $OutFile) -or ((Get-Item $OutFile).Length -eq 0)) {
        throw "Failed to download $Url."
    }
}

function Expand-ZipSafe {
    param(
        [string]$ZipPath,
        [string]$Destination
    )
    try {
        Expand-Archive -Path $ZipPath -DestinationPath $Destination -Force
    } catch {
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [System.IO.Compression.ZipFile]::ExtractToDirectory($ZipPath, $Destination)
    }
}

function Stop-InstalledTunnoProcesses {
    param([string]$TargetDir)

    $existingCli = Join-Path $TargetDir "tunno.exe"
    if (Test-Path $existingCli) {
        try {
            & $existingCli daemon stop 2>$null | Out-Null
        } catch {
            # Ignore if daemon is not running
        }
    }

    $normDir = $TargetDir.TrimEnd("\").ToLowerInvariant()
    $getMatching = {
        Get-Process -Name "tunno", "Tunno", "tun" -ErrorAction SilentlyContinue | Where-Object {
            try {
                $p = $_.Path
                $p -and $p.ToLowerInvariant().StartsWith($normDir + "\")
            } catch {
                $false
            }
        }
    }

    # Wait up to 3s for graceful exit so Windows releases binary file locks
    for ($i = 0; $i -lt 15; $i++) {
        $procs = @(& $getMatching)
        if ($procs.Count -eq 0) { return }
        Start-Sleep -Milliseconds 200
    }

    # Force-stop remaining Tunno processes inside InstallDir only
    foreach ($proc in @(& $getMatching)) {
        try {
            Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
        } catch {
            # Ignore race if already exited
        }
    }
    Start-Sleep -Milliseconds 400
}

# Detect architecture (amd64 / arm64)
$Arch = $null
try {
    $osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
    switch ($osArch) {
        "x64"   { $Arch = "amd64" }
        "arm64" { $Arch = "arm64" }
    }
} catch {
    # Fallback for older .NET Framework runtimes
}
if (-not $Arch) {
    $envArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    switch ($envArch.ToUpperInvariant()) {
        "AMD64" { $Arch = "amd64" }
        "ARM64" { $Arch = "arm64" }
        default { throw "Unsupported Windows architecture: $envArch" }
    }
}

# Resolve release version
if ($env:TUNNO_VERSION) {
    $Version = $env:TUNNO_VERSION.TrimStart("v")
} else {
    $Version = Resolve-LatestVersion -Repository $Repo
}

Write-Host "Installing Tunno v$Version for windows/$Arch..." -ForegroundColor Cyan

$ZipUrl = "https://github.com/$Repo/releases/download/v$Version/tunno_${Version}_windows_${Arch}.zip"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("tunno-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    $ZipPath = Join-Path $TmpDir "tunno.zip"
    Write-Host "Downloading $ZipUrl..."
    Download-FileWithProgress -Url $ZipUrl -OutFile $ZipPath

    $ExtractDir = Join-Path $TmpDir "extracted"
    New-Item -ItemType Directory -Path $ExtractDir -Force | Out-Null
    Expand-ZipSafe -ZipPath $ZipPath -Destination $ExtractDir

    $SrcCli = Join-Path $ExtractDir "tunno.exe"
    $SrcGui = Join-Path $ExtractDir "Tunno.exe"
    if (-not (Test-Path $SrcCli) -or -not (Test-Path $SrcGui)) {
        throw "Downloaded archive is missing tunno.exe or Tunno.exe."
    }

    Stop-InstalledTunnoProcesses -TargetDir $InstallDir
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null

    $DstCli = Join-Path $InstallDir "tunno.exe"
    $DstAlias = Join-Path $InstallDir "tun.exe"
    $DstGui = Join-Path $InstallDir "Tunno.exe"

    Copy-Item -Path $SrcCli -Destination $DstCli -Force
    Copy-Item -Path $SrcCli -Destination $DstAlias -Force
    Copy-Item -Path $SrcGui -Destination $DstGui -Force

    # Clear Mark-of-the-Web zone identifier to reduce extra SmartScreen prompts on CLI binaries
    foreach ($bin in @($DstCli, $DstAlias, $DstGui)) {
        Unblock-File -Path $bin -ErrorAction SilentlyContinue
    }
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
