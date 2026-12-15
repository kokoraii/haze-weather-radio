#!/usr/bin/env sh
# Installs the sherpa-onnx speech recognition model used by haze-asr for IVR
# voice lookup: NVIDIA Parakeet TDT 0.6B v3 (int8), which recognizes English,
# French and Spanish among 25 European languages. The archive is about 650 MB.
#
# Usage: sh install-asr-model.sh [destination-dir]
# Set HAZE_ASR_MODEL_SHA256 to pin the archive digest; the installer always
# prints the digest it downloaded so it can be pinned.
set -eu

model_name="sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8"
model_url="https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/$model_name.tar.bz2"
expected_sha256="${HAZE_ASR_MODEL_SHA256:-}"

script_dir="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
if [ "$(basename -- "$(dirname -- "$script_dir")")" = "managed" ]; then
  runtime_root="$(CDPATH= cd -- "$script_dir/../.." && pwd)"
else
  runtime_root="$(CDPATH= cd -- "$script_dir/.." && pwd)"
fi
destination="${1:-$runtime_root/runtime/models/asr/$model_name}"
models_dir="$(dirname -- "$destination")"

file_sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v sha256 >/dev/null 2>&1; then
    sha256 -q "$1"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "A SHA-256 utility is required" >&2
    return 1
  fi
}

if [ -f "$destination/tokens.txt" ]; then
  echo "ASR model is already installed: $destination"
  exit 0
fi
if [ -e "$destination" ]; then
  echo "Refusing to replace an incomplete model directory: $destination" >&2
  exit 1
fi

mkdir -p "$models_dir"
staging="$(mktemp -d "$models_dir/.install.XXXXXX")"
trap 'rm -rf -- "$staging"' EXIT HUP INT TERM
archive="$staging/$model_name.tar.bz2"
if command -v curl >/dev/null 2>&1; then
  curl --fail --location --proto '=https' --tlsv1.2 --output "$archive" "$model_url"
elif command -v fetch >/dev/null 2>&1; then
  fetch -o "$archive" "$model_url"
else
  echo "curl or fetch is required to install the ASR model" >&2
  exit 1
fi

downloaded_sha="$(file_sha256 "$archive")"
echo "Downloaded $model_name.tar.bz2 with SHA-256 $downloaded_sha"
if [ -n "$expected_sha256" ] && [ "$downloaded_sha" != "$expected_sha256" ]; then
  echo "Downloaded ASR model failed SHA-256 verification" >&2
  exit 1
fi

tar -xjf "$archive" -C "$staging"
if [ ! -f "$staging/$model_name/tokens.txt" ]; then
  echo "The ASR model archive did not contain $model_name/tokens.txt" >&2
  exit 1
fi
rm -rf -- "$staging/$model_name/test_wavs"
chmod -R go-w "$staging/$model_name"
mv -- "$staging/$model_name" "$destination"
echo "Installed ASR model: $destination"
