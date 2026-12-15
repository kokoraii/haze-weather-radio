# Installs the sherpa-onnx speech recognition model used by haze-asr for IVR
# voice lookup: NVIDIA Parakeet TDT 0.6B v3 (int8), which recognizes English,
# French and Spanish among 25 European languages. The archive is about 650 MB.
#
# Set HAZE_ASR_MODEL_SHA256 (or pass -ExpectedSHA256) to pin the archive
# digest; the installer always prints the digest it downloaded.
param(
    [string] $Destination = "",
    [string] $ExpectedSHA256 = $env:HAZE_ASR_MODEL_SHA256
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$ModelName = "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8"
$ModelURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/$ModelName.tar.bz2"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$ScriptParentName = Split-Path -Leaf (Split-Path -Parent $ScriptDir)
$RuntimeRoot = if ($ScriptParentName -eq "managed") {
    [System.IO.Path]::GetFullPath((Join-Path $ScriptDir "..\.."))
} else {
    [System.IO.Path]::GetFullPath((Join-Path $ScriptDir ".."))
}
if ([string]::IsNullOrWhiteSpace($Destination)) {
    $Destination = Join-Path $RuntimeRoot "runtime\models\asr\$ModelName"
}
$Destination = [System.IO.Path]::GetFullPath($Destination)
$ModelsDir = Split-Path -Parent $Destination

if (Test-Path -LiteralPath (Join-Path $Destination "tokens.txt") -PathType Leaf) {
    Write-Host "ASR model is already installed: $Destination"
    exit 0
}
if (Test-Path -LiteralPath $Destination) {
    throw "Refusing to replace an incomplete model directory: $Destination"
}

New-Item -ItemType Directory -Force -Path $ModelsDir | Out-Null
$Staging = Join-Path $ModelsDir ".install.$PID"
New-Item -ItemType Directory -Force -Path $Staging | Out-Null
try {
    $Archive = Join-Path $Staging "$ModelName.tar.bz2"
    Invoke-WebRequest -Uri $ModelURL -OutFile $Archive -MaximumRedirection 5
    $DownloadedSHA = (Get-FileHash -LiteralPath $Archive -Algorithm SHA256).Hash.ToLowerInvariant()
    Write-Host "Downloaded $ModelName.tar.bz2 with SHA-256 $DownloadedSHA"
    if (-not [string]::IsNullOrWhiteSpace($ExpectedSHA256) -and $DownloadedSHA -ne $ExpectedSHA256.Trim().ToLowerInvariant()) {
        throw "Downloaded ASR model failed SHA-256 verification"
    }
    tar -xjf $Archive -C $Staging
    if ($LASTEXITCODE -ne 0) {
        throw "Extracting the ASR model archive failed"
    }
    $Extracted = Join-Path $Staging $ModelName
    if (-not (Test-Path -LiteralPath (Join-Path $Extracted "tokens.txt") -PathType Leaf)) {
        throw "The ASR model archive did not contain $ModelName/tokens.txt"
    }
    $TestWavs = Join-Path $Extracted "test_wavs"
    if (Test-Path -LiteralPath $TestWavs) {
        Remove-Item -LiteralPath $TestWavs -Recurse -Force
    }
    Move-Item -LiteralPath $Extracted -Destination $Destination
} finally {
    if (Test-Path -LiteralPath $Staging) {
        Remove-Item -LiteralPath $Staging -Recurse -Force
    }
}

Write-Host "Installed ASR model: $Destination"
