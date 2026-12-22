# Rumpty CLI installer for Windows (PowerShell 5.1 or later)
#
#   irm https://github.com/cloverworks-hq/rumpty-cli/releases/latest/download/install.ps1 | iex
#   $env:RUMPTY_VERSION = "v1.3.0"; irm https://github.com/cloverworks-hq/rumpty-cli/releases/latest/download/install.ps1 | iex
#
# Env overrides:
#   RUMPTY_VERSION      Install a specific tag (e.g. v1.3.0). Default: latest release.
#   RUMPTY_INSTALL_DIR  Where to place rumpty.exe.
#                       Default: $env:LOCALAPPDATA\Programs\rumpty
#   RUMPTY_BASE_URL     Base URL for release archives. Default: GitHub releases.
#                       Point at your own bucket/CDN mirror to avoid GitHub.
#   RUMPTY_SKIP_VERIFY  Set to 1 to install even when the checksum or signature
#                       is missing. A checksum or signature that does not
#                       match always stops the install. Not recommended.
#   RUMPTY_FORCE        Set to 1 to reinstall even when that version is already
#                       installed.

function Install-Rumpty {
    [Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSAvoidUsingWriteHost', '', Justification = 'Installer output is for the person running it')]
    param()
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    Set-StrictMode -Version 2.0

    if ($env:OS -ne 'Windows_NT') { throw "install.ps1 is for Windows; on Linux and macOS run: curl -fsSL https://get.rumptycloud.com | sh" }

    $repo = 'cloverworks-hq/rumpty-cli'
    $baseUrl = if ($env:RUMPTY_BASE_URL) { $env:RUMPTY_BASE_URL.TrimEnd('/') } else { "https://github.com/$repo/releases/download" }
    $installDir = if ($env:RUMPTY_INSTALL_DIR) { $env:RUMPTY_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\rumpty' }
    $installDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($installDir)

    function Write-Info([string]$msg) { Write-Host '==> ' -ForegroundColor Blue -NoNewline; Write-Host $msg }
    function Write-Warn([string]$msg) { Write-Host 'warn: ' -ForegroundColor Yellow -NoNewline; Write-Host $msg }
    function Skip-OrFail([string]$msg) {
        if ($env:RUMPTY_SKIP_VERIFY -eq '1') { Write-Warn "$msg; installing anyway (RUMPTY_SKIP_VERIFY=1)" }
        else { throw "$msg; set RUMPTY_SKIP_VERIFY=1 to install anyway" }
    }
    function Get-Url([string]$url, [string]$outFile) {
        Invoke-WebRequest -Uri $url -OutFile $outFile -UseBasicParsing
    }
    function Test-SignatureRequired([string]$version) {
        $parts = $version.Split('-')[0].Split('.')
        try { return ([version]"$($parts[0]).$($parts[1]).$($parts[2])") -ge [version]'0.0.8' } catch { return $true }
    }
    function Get-SignerForTag([string]$tag) {
        if ($tag -in 'v0.0.8', 'v0.0.9', 'v0.0.10', 'v0.0.11') { return 'Sanmo-Labs/rumpty-cli' }
        return $repo
    }

    if ($PSVersionTable.PSVersion.Major -lt 6) {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    }

    $nativeArch = try { (Get-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment' -Name PROCESSOR_ARCHITECTURE).PROCESSOR_ARCHITECTURE } catch { $null }
    if (-not $nativeArch) { $nativeArch = $env:PROCESSOR_ARCHITEW6432 }
    if (-not $nativeArch) { $nativeArch = $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($nativeArch) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "unsupported architecture: $nativeArch; download from https://github.com/$repo/releases" }
    }

    $tag = $env:RUMPTY_VERSION
    if (-not $tag) {
        Write-Info 'Resolving latest release...'
        $latest = $null
        try {
            $resp = Invoke-WebRequest -Uri "https://github.com/$repo/releases/latest" -Method Head -UseBasicParsing
            $base = $resp.BaseResponse
            if ($base.PSObject.Properties['ResponseUri']) { $latest = $base.ResponseUri.AbsoluteUri }
            else { $latest = $base.RequestMessage.RequestUri.AbsoluteUri }
        } catch { $latest = $null }
        if ($latest -match '/tag/(v[0-9]+\.[0-9]+\.[0-9]+)$') { $tag = $Matches[1] }
        else { throw 'could not resolve latest version; set $env:RUMPTY_VERSION = "vX.Y.Z"' }
    }
    $version = $tag -replace '^v', ''

    $existing = Join-Path $installDir 'rumpty.exe'
    if ($env:RUMPTY_FORCE -ne '1' -and (Test-Path -LiteralPath $existing -PathType Leaf)) {
        $current = $null
        try { $current = (((& $existing --version 2>$null) | Select-Object -First 1) -split ' ')[1] } catch { $current = $null }
        if ($current -eq $version) {
            if ($env:RUMPTY_VERSION) { Write-Info "rumpty $tag is already installed at $existing" }
            else { Write-Info "rumpty $tag is already installed at $existing, and is the latest version" }
            Write-Info 'Nothing to do. Set RUMPTY_FORCE=1 to reinstall.'
            return
        }
    }

    $archive = "rumpty-cli_${version}_windows_${arch}.zip"
    $sumsUrl = "$baseUrl/$tag/rumpty-cli_${version}_checksums.txt"
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("rumpty-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null

    try {
        Write-Info "Downloading rumpty $tag (windows/$arch)..."
        $archivePath = Join-Path $tmp $archive
        try { Get-Url "$baseUrl/$tag/$archive" $archivePath } catch { throw "download failed: $baseUrl/$tag/$archive ($($_.Exception.Message))" }

        $sumsPath = Join-Path $tmp 'checksums.txt'
        $checksumOk = $false
        try { Get-Url $sumsUrl $sumsPath; $haveSums = $true } catch { $haveSums = $false }
        if (-not $haveSums) {
            Skip-OrFail "checksums for $tag not found"
        } else {
            $expected = $null
            foreach ($line in Get-Content -LiteralPath $sumsPath) {
                $fields = -split $line
                if ($fields.Count -eq 2 -and ($fields[1] -eq $archive -or $fields[1] -eq "*$archive")) { $expected = $fields[0].ToLowerInvariant(); break }
            }
            if ($expected -notmatch '^[0-9a-f]{64}$') { throw "checksums for $tag have no valid entry for $archive" }
            $actual = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
            if ($actual -ne $expected) { throw 'checksum verification failed' }
            Write-Info 'Checksum OK'
            $checksumOk = $true
        }

        if ($checksumOk) {
            if (-not (Get-Command cosign -ErrorAction SilentlyContinue)) {
                Write-Info 'Install cosign to also verify the release signature'
            } else {
                $bundlePath = Join-Path $tmp 'checksums.txt.sigstore.json'
                try { Get-Url "$sumsUrl.sigstore.json" $bundlePath; $haveSig = $true } catch { $haveSig = $false }
                if (-not $haveSig) {
                    if (Test-SignatureRequired $version) { Skip-OrFail "signature for $tag is missing" }
                    else { Write-Warn "no signature for $tag; skipping signature verification" }
                } else {
                    $identity = "https://github.com/$(Get-SignerForTag $tag)/.github/workflows/release.yml@refs/tags/$tag"
                    $ErrorActionPreference = 'Continue'
                    & cosign verify-blob --bundle $bundlePath --certificate-identity $identity --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' $sumsPath 2>&1 | Out-Null
                    $cosignExit = $LASTEXITCODE
                    $ErrorActionPreference = 'Stop'
                    if ($cosignExit -ne 0) { throw 'signature verification failed' }
                    Write-Info 'Signature OK'
                }
            }
        }

        $extractDir = Join-Path $tmp 'x'
        Expand-Archive -LiteralPath $archivePath -DestinationPath $extractDir -Force
        $exe = Join-Path $extractDir 'rumpty.exe'
        if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) { throw "binary 'rumpty.exe' not found in archive" }

        New-Item -ItemType Directory -Path $installDir -Force | Out-Null
        $target = Join-Path $installDir 'rumpty.exe'
        try {
            Copy-Item -LiteralPath $exe -Destination "$target.new" -Force
            Move-Item -LiteralPath "$target.new" -Destination $target -Force
        }
        catch { throw "could not write $target; close any running rumpty and try again ($($_.Exception.Message))" }
        Write-Info "Installed rumpty -> $target"
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    $envKey = Get-Item -Path 'HKCU:\Environment' -ErrorAction SilentlyContinue
    if (-not $envKey) { $envKey = New-Item -Path 'HKCU:\Environment' }
    $userPath = if ($envKey) { [string]$envKey.GetValue('Path', '', 'DoNotExpandEnvironmentNames') } else { '' }
    $entries = @($userPath -split ';' | Where-Object { $_ })
    $onPath = $entries | Where-Object { [Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') -ieq $installDir.TrimEnd('\') }
    if (-not $onPath) {
        $newPath = (@($entries) + $installDir) -join ';'
        Set-ItemProperty -Path 'HKCU:\Environment' -Name Path -Value $newPath -Type ExpandString
        $ping = 'RUMPTY_INSTALL_' + [guid]::NewGuid().ToString('N')
        [Environment]::SetEnvironmentVariable($ping, '1', 'User')
        [Environment]::SetEnvironmentVariable($ping, $null, 'User')
        Write-Info "Added $installDir to your user Path"
    }
    if (-not (($env:Path -split ';') | Where-Object { $_.TrimEnd('\') -ieq $installDir.TrimEnd('\') })) {
        $env:Path = "$env:Path;$installDir"
    }

    $versionOut = try { (& $target --version 2>$null | Select-Object -First 1) } catch { $null }
    if (-not $versionOut) { $versionOut = $tag }

    Write-Host ''
    Write-Host "  Rumpty CLI installed   $versionOut"
    Write-Host "  $target"
    Write-Host ''
    Write-Host '  Get started'
    Write-Host ''
    Write-Host '  1. Sign in             rumpty login'
    Write-Host '  2. Open your first VM  rumpty ssh <vm-name> --ws <workspace>'
    Write-Host ''
    Write-Host '  Open a new terminal if rumpty is not found.'
    Write-Host '  For CI or scripts, create an API key at https://console.rumptycloud.com/profile'
    Write-Host '  and pipe it to rumpty login --token-stdin or set RUMPTY_API_KEY.'
    Write-Host ''
    Write-Host '  Manage everything at https://console.rumptycloud.com'
    Write-Host ''
}

Install-Rumpty
