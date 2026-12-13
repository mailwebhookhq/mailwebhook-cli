#!/usr/bin/env bash
# Generate in a disposable directory so validation or tool failures leave the CLI intact.
set -euo pipefail

phase=${1:-}
mode=${2:-}
case "$phase" in
    1|2|3|4) ;;
    *) echo 'PHASE must be 1, 2, 3, or 4' >&2; exit 2 ;;
esac
case "$mode" in
    write|check) ;;
    *) echo 'Usage: generate.sh PHASE write|check' >&2; exit 2 ;;
esac

export GOTOOLCHAIN=go1.27.1
export SPEAKEASY_DISABLE_TELEMETRY=true
cd "$(dirname "$0")/.."
root="$(pwd -P)"

version=2.969.8
checksum=1a355c2518d3b8ade0049a6c51cc3357acb375d241fba154ad91375104b3831d
cache="$root/bin/.speakeasy"
archive="openapi-generation-v$version.tar.gz"
scratch="$(mktemp -d)"
trap 'rm -rf -- "$scratch"' EXIT

mkdir -p "$cache"
if [[ ! -f "$cache/$archive" ]]; then
    curl --fail --silent --show-error --location \
        "https://codeload.github.com/speakeasy-api/openapi-generation/tar.gz/refs/tags/v$version" \
        --output "$scratch/$archive"
    mv "$scratch/$archive" "$cache/$archive"
fi
printf '%s  %s\n' "$checksum" "$cache/$archive" | shasum -a 256 --check --status
mkdir -p "$scratch/source"
tar -xzf "$cache/$archive" -C "$scratch/source" --strip-components=1
# Apply compatibility fixes to the verified generator before compiling it.
patch -s -f -F 0 -d "$scratch/source" -p1 < generation/speakeasy-dry-run.patch
patch -s -f -F 0 -d "$scratch/source" -p1 < generation/speakeasy-optional-body.patch

go build -C "$scratch/source" -mod=readonly -o "$scratch/tools/" ./cmd/generate ./cmd/overlay
"$scratch/tools/overlay" -s api/openapi.json -overlay generation/cli.overlay.yaml -out "$scratch/overlaid.yaml"
go run -mod=readonly ./internal/generation "$phase" "$scratch/overlaid.yaml" generation/commands.yaml "$scratch/openapi.json"

output="$scratch/generated"
mkdir -p "$output/.speakeasy"
cp .speakeasy/gen.yaml "$output/.speakeasy/gen.yaml"
# Speakeasy leaves its supported registration hook intact when it already exists.
mkdir -p "$output/internal/cli/custom"
cp internal/cli/custom/*.go "$output/internal/cli/custom/"
# Keep the SDK hooks Speakeasy generates once and allows projects to maintain.
mkdir -p "$output/internal/sdk/sdkinternal/hooks"
cp internal/sdk/sdkinternal/hooks/{registration.go,registration_test.go} "$output/internal/sdk/sdkinternal/hooks/"
"$scratch/tools/generate" -s "$scratch/openapi.json" -o "$output" -l cli \
    -license agpl-3.0-only -skip-compile -skip-versioning

# Copy the buildable source and notices. Release workflow and generated docs have separate owners.
cp -R internal/generation "$output/internal/generation"
go mod tidy -C "$output"
go build -C "$output" -mod=readonly -trimpath -o "$scratch/bin/" ./cmd/mailwebhook

if [[ "$mode" == check ]]; then
    diff -ru "$output/cmd" cmd
    diff -ru -x generation "$output/internal" internal
    for file in go.mod go.sum LICENSE NOTICE; do
        diff -u "$output/$file" "$file"
    done
else
    mkdir -p cmd internal
    rsync -r --delete "$output/cmd/" cmd/
    rsync -r --delete --exclude /generation/ "$output/internal/" internal/
    for file in go.mod go.sum LICENSE NOTICE; do
        cp "$output/$file" "$file"
    done
fi
