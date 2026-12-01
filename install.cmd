<# : the batch half: cmd runs these lines, PowerShell reads them as a comment
@echo off
setlocal
set "AZALEAJS_INSTALL_SELF=%~f0"
powershell -NoProfile -ExecutionPolicy Bypass -Command "try { iex (Get-Content -Raw -LiteralPath $env:AZALEAJS_INSTALL_SELF) } catch { Write-Host ('azaleajs-install: ' + $_) -ForegroundColor Red; exit 1 }"
exit /b %ERRORLEVEL%
#>
# Installs the azaleajs CLI on Windows from a GitHub release: the x86_64 build, checked against the release's
# SHA256SUMS, into %LOCALAPPDATA%\azaleajs\bin, which it adds to your user PATH. One file for both shells:
#
#   cmd:         curl -fsSL -o "%TEMP%\azaleajs-install.cmd" https://github.com/SunkenNet/azaleajs/releases/latest/download/install.cmd && "%TEMP%\azaleajs-install.cmd"
#   PowerShell:  irm https://github.com/SunkenNet/azaleajs/releases/latest/download/install.cmd | iex
#
# The environment picks the rest: AZALEAJS_VERSION (default the latest release), AZALEAJS_INSTALL_DIR,
# AZALEAJS_NO_MODIFY_PATH=1, AZALEAJS_NO_MCP=1 (else the MCP server is registered with the coding agents found here,
# as `azaleajs mcp install` does).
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
    foreach ($name in @($Asset, 'SHA256SUMS')) {
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile (Join-Path $Tmp $name)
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
    if (-not $env:AZALEAJS_NO_MCP) {
        & $exe mcp install
        if ($LASTEXITCODE -ne 0) { Write-Host 'azaleajs-install: the MCP server was not registered everywhere; run: azaleajs mcp install' }
    }
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
