#!/bin/sh
# Build the native CLI + matching Skill files from a macOS/Linux build host.
# Backend executables and their licenses are deliberately not redistributed here.
set -eu
cd "$(dirname "$0")/.."
out=$(pwd)/dist/packages
mkdir -p "$out"
stage=$(mktemp -d "${TMPDIR:-/tmp}/hv-release.XXXXXX")
trap 'rm -rf "$stage"' EXIT HUP INT TERM

go build -trimpath -o "$stage/export-hv" ./cmd/hv
for platform in darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  system=${platform%/*} arch=${platform#*/}
  label=$system name=hv
  case "$system" in darwin) label=macos ;; windows) name=hv.exe ;; esac
  bundle="$stage/hv-$label-$arch"
  mkdir -p "$bundle"
  CGO_ENABLED=0 GOOS=$system GOARCH=$arch go build -trimpath -o "$bundle/$name" ./cmd/hv
  HV_ROOT= "$stage/export-hv" install-skills "$bundle/skills" >/dev/null
  cp README.md "$bundle/README.md"
  if [ "$system" = windows ]; then
    archive=$bundle.zip
    (cd "$stage" && zip -qr "$archive" "${bundle##*/}")
  else
    archive=$bundle.tar.gz
    tar -czf "$archive" -C "$stage" "${bundle##*/}"
  fi
  mv "$archive" "$out/"
  printf '%s\n' "$out/${archive##*/}"
done
