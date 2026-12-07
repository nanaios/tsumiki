# Download script of the Tsumiki plugin for Claude Code (Windows).
#
#   install.ps1 <version>
#
# Makes sure that tsumiki.exe of the given version is in
# %USERPROFILE%\.tsumiki\bin\<version>\ ($env:TSUMIKI_HOME\bin\<version>\) and
# prints its path on stdout. On first use of a version it downloads that
# release from GitHub and checks it against the release's checksums.txt.
# Messages go to stderr. bin\tsumiki.cmd (and bin/tsumiki under Git Bash) call
# it; TSUMIKI_DOWNLOAD_URL replaces the URL of the folder with the release
# files.
param([Parameter(Mandatory = $true)][string]$Version)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

function Fail([string]$Message) {
    [Console]::Error.WriteLine("tsumiki (plugin launcher): $Message")
    exit 1
}

$tsumikiHome = if ($env:TSUMIKI_HOME) { $env:TSUMIKI_HOME } else { Join-Path $env:USERPROFILE '.tsumiki' }
$dir = Join-Path $tsumikiHome "bin\$Version"
$exe = Join-Path $dir 'tsumiki.exe'
if (Test-Path -LiteralPath $exe -PathType Leaf) {
    Write-Output $exe
    exit 0
}

$arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
switch ($arch) {
    'AMD64' { $goarch = 'amd64' }
    'ARM64' { $goarch = 'arm64' }
    default { Fail "there is no Tsumiki release for $arch; build tsumiki from source and set TSUMIKI_BIN to it" }
}

$name = "tsumiki_${Version}_windows_$goarch"
$url = if ($env:TSUMIKI_DOWNLOAD_URL) { $env:TSUMIKI_DOWNLOAD_URL.TrimEnd('/') } else { "https://github.com/nanaios/tsumiki/releases/download/v$Version" }
# Windows PowerShell 5.1 may not offer TLS 1.2 by default.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$bin = Join-Path $tsumikiHome 'bin'
try {
    New-Item -ItemType Directory -Force -Path $bin | Out-Null
} catch {
    Fail "cannot create ${bin}: $($_.Exception.Message)"
}
$tmp = Join-Path $bin ('.download.' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    [Console]::Error.WriteLine("tsumiki (plugin launcher): downloading Tsumiki $Version (windows/$goarch) from $url (once per version)")
    $zip = Join-Path $tmp "$name.zip"
    $sums = Join-Path $tmp 'checksums.txt'
    foreach ($file in @(@("$url/$name.zip", $zip), @("$url/checksums.txt", $sums))) {
        try {
            Invoke-WebRequest -UseBasicParsing -Uri $file[0] -OutFile $file[1]
        } catch {
            Fail "could not download $($file[0]): $($_.Exception.Message)"
        }
    }

    $want = $null
    foreach ($line in Get-Content -LiteralPath $sums) {
        $parts = $line.Trim() -split '\s+', 2
        if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq "$name.zip") {
            $want = $parts[0]
        }
    }
    if (-not $want) { Fail "$name.zip is not listed in checksums.txt" }
    # .NET instead of Get-FileHash and Expand-Archive: those cmdlets fail to
    # load when the module path of PowerShell 7 leaks into Windows PowerShell.
    $stream = [IO.File]::OpenRead($zip)
    try {
        $got = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($stream)).Replace('-', '')
    } finally {
        $stream.Dispose()
    }
    if ($got -ne $want) { Fail "the checksum of $name.zip does not match checksums.txt" }

    try {
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, $tmp)
    } catch {
        Fail "could not unpack ${name}.zip: $($_.Exception.Message)"
    }
    $new = Join-Path $tmp $name
    if (-not (Test-Path -LiteralPath (Join-Path $new 'tsumiki.exe') -PathType Leaf)) { Fail "$name.zip has no tsumiki.exe" }

    # Another launcher may have finished first. A virus scanner may hold the
    # new files for a moment, so the move is tried a few times.
    for ($try = 1; -not (Test-Path -LiteralPath $exe -PathType Leaf); $try++) {
        try {
            if (Test-Path -LiteralPath $dir) { Remove-Item -LiteralPath $dir -Recurse -Force }
            Move-Item -LiteralPath $new -Destination $dir
        } catch {
            if ($try -ge 5) { Fail "could not move the program to ${dir}: $($_.Exception.Message)" }
            Start-Sleep -Milliseconds 400
        }
    }
    [Console]::Error.WriteLine("tsumiki (plugin launcher): installed $exe")
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
Write-Output $exe
