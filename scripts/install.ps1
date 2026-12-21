[CmdletBinding(SupportsShouldProcess)]
param(
    [string]$Version = 'latest',
    [string]$InstallDir = (Join-Path $PWD 'companyledger-server')
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$repo = 'raydenhui/CompanyLedger-Server'
if ($Version -eq 'latest') {
    $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$repo/releases/latest"
    $tag = [string]$release.tag_name
} else {
    $tag = $Version
}

if ([string]::IsNullOrWhiteSpace($tag)) {
    throw 'Could not resolve release tag.'
}

$archive = "companyledger-server-$tag-windows-amd64.zip"
$baseUrl = "https://github.com/$repo/releases/download/$tag"
Write-Host "Will install $archive into $InstallDir"

if (-not $PSCmdlet.ShouldProcess($InstallDir, "Download and extract $archive")) {
    return
}

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("cl-install-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmpDir | Out-Null
try {
    $zipPath = Join-Path $tmpDir $archive
    $sumPath = Join-Path $tmpDir 'checksums.txt'
    Invoke-WebRequest -Uri "$baseUrl/$archive" -OutFile $zipPath
    Invoke-WebRequest -Uri "$baseUrl/checksums.txt" -OutFile $sumPath

    $line = Get-Content $sumPath | Where-Object { $_ -match ([regex]::Escape($archive) + '$') } | Select-Object -First 1
    if (-not $line) { throw "Checksum entry missing for $archive." }
    $expected = ($line -split '\s+')[0].ToLowerInvariant()
    $actual = (Get-FileHash -Path $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expected -ne $actual) { throw "SHA256 mismatch for $archive." }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    Expand-Archive -Path $zipPath -DestinationPath $InstallDir -Force
    $exe = Join-Path $InstallDir 'companyledger-server.exe'
    Write-Host "Installed: $exe"
    Write-Host "Start with: `$env:DATA_DIR='.\data'; `$env:PORT='8080'; & '$exe'"
} finally {
    Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
