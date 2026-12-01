# Installs the azaleajs CLI on Windows from a GitHub release: the x86_64 build, checked against the release's
# SHA256SUMS, into %LOCALAPPDATA%\azaleajs\bin, which it adds to your user PATH.
#
#   irm https://github.com/SunkenNet/azaleajs/releases/latest/download/install.ps1 | iex
#
# The environment picks the rest: AZALEAJS_VERSION (default the latest release), AZALEAJS_INSTALL_DIR,
# AZALEAJS_NO_MODIFY_PATH=1. A private repository: log the GitHub CLI in (gh auth login), or set GITHUB_TOKEN.
# Afterwards `azaleajs update` keeps it current, and it says when a newer release is out.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
# Windows PowerShell 5.1 on an older .NET offers GitHub TLS 1.0, and GitHub closes the connection.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$Repo = if ($env:AZALEAJS_REPO) { $env:AZALEAJS_REPO } else { 'SunkenNet/azaleajs' }
$Dir = if ($env:AZALEAJS_INSTALL_DIR) { $env:AZALEAJS_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'azaleajs\bin' }
$Tag = ''
if ($env:AZALEAJS_VERSION -and $env:AZALEAJS_VERSION -ne 'latest') { $Tag = 'v' + $env:AZALEAJS_VERSION.TrimStart('v') }

# x86_64 runs on ARM64 Windows 11 under emulation.
$Asset = 'azaleajs-x86_64-pc-windows-msvc.exe'
$Tmp = Join-Path ([IO.Path]::GetTempPath()) ('azaleajs-install-' + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $Tmp | Out-Null

function Get-Release {
    $base = if ($Tag) { "https://github.com/$Repo/releases/download/$Tag" } else { "https://github.com/$Repo/releases/latest/download" }
    try {
        foreach ($name in @($Asset, 'SHA256SUMS')) {
            Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile (Join-Path $Tmp $name)
        }
        return
    } catch { }
    if ((Get-Command gh -ErrorAction SilentlyContinue) -and (gh auth status 2>$null; $LASTEXITCODE -eq 0)) {
        Write-Host 'azaleajs-install: downloading with the GitHub CLI'
        $tagArgs = if ($Tag) { @($Tag) } else { @() }
        gh release download @tagArgs -R $Repo -p $Asset -p SHA256SUMS -D $Tmp --clobber
        if ($LASTEXITCODE -eq 0) { return }
    }
    $token = if ($env:GITHUB_TOKEN) { $env:GITHUB_TOKEN } else { $env:GH_TOKEN }
    if (-not $token) { throw "could not download $Asset from $Repo (a private repository needs gh auth login or GITHUB_TOKEN)" }
    Write-Host 'azaleajs-install: downloading with GITHUB_TOKEN'
    $api = if ($Tag) { "https://api.github.com/repos/$Repo/releases/tags/$Tag" } else { "https://api.github.com/repos/$Repo/releases/latest" }
    $headers = @{ Authorization = "Bearer $token"; Accept = 'application/vnd.github+json' }
    $release = Invoke-RestMethod -Uri $api -Headers $headers
    foreach ($name in @($Asset, 'SHA256SUMS')) {
        $found = $release.assets | Where-Object { $_.name -eq $name } | Select-Object -First 1
        if (-not $found) { throw "the release has no $name" }
        $download = @{ Authorization = "Bearer $token"; Accept = 'application/octet-stream' }
        Invoke-WebRequest -UseBasicParsing -Uri $found.url -Headers $download -OutFile (Join-Path $Tmp $name)
    }
}

try {
    Write-Host "azaleajs-install: installing $Asset ($(if ($Tag) { $Tag } else { 'latest release' })) from $Repo"
    Get-Release
    $line = Get-Content (Join-Path $Tmp 'SHA256SUMS') | Where-Object { ($_ -split '\s+', 2)[1].TrimStart('*') -eq $Asset } | Select-Object -First 1
    if (-not $line) { throw "SHA256SUMS has no line for $Asset" }
    $expected = ($line -split '\s+')[0].ToLower()
    $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $Tmp $Asset)).Hash.ToLower()
    if ($expected -ne $actual) { throw "checksum mismatch for $($Asset): expected $expected, got $actual" }

    New-Item -ItemType Directory -Force -Path $Dir | Out-Null
    $exe = Join-Path $Dir 'azaleajs.exe'
    if (Test-Path $exe) {
        # A running azaleajs.exe cannot be overwritten, but it can be renamed; azaleajs removes the .old on its next start.
        Move-Item -Force $exe "$exe.old"
    }
    Move-Item -Force (Join-Path $Tmp $Asset) $exe
    Write-Host "azaleajs-install: installed $exe"

    if (-not $env:AZALEAJS_NO_MODIFY_PATH) {
        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $parts = if ($userPath) { $userPath -split ';' } else { @() }
        if ($parts -notcontains $Dir) {
            [Environment]::SetEnvironmentVariable('Path', (($parts + $Dir) -join ';').Trim(';'), 'User')
            Write-Host "azaleajs-install: added $Dir to your user PATH; open a new terminal to use it"
        }
        if (($env:Path -split ';') -notcontains $Dir) { $env:Path = "$env:Path;$Dir" }
    }
    & $exe --version
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
