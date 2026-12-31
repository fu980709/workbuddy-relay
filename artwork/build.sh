#!/bin/sh
# Requires macOS and Apple Command Line Tools. No third-party dependencies.
set -eu
cd "$(dirname "$0")"
mkdir Relay.iconset
trap 'rm -f Relay.iconset/icon_*.png; rmdir Relay.iconset' EXIT
/usr/bin/xcrun swift draw.swift
/usr/bin/iconutil -c icns -o Relay.icns Relay.iconset
