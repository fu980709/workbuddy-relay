#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
VERSION=$(awk -F'"' '/^const version = "/ {print $2}' storage.go)
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
[[ "$VERSION" == "$(plutil -extract CFBundleShortVersionString raw Info.plist)" ]]
grep -Fq "version=\"$VERSION.0\"" relay.manifest
grep -Fq "version: \"$VERSION\"" optional/relay-handoff/SKILL.md
DEST="${1:-$ROOT/../outputs/WorkBuddyRelay-$VERSION}"
mkdir -p "$DEST"
DEST=$(cd "$DEST" && pwd)
TEMP=$(mktemp -d "${TMPDIR:-/tmp}/relay-build.XXXXXXXX")
trap 'rm -rf -- "$TEMP"' EXIT
export COPYFILE_DISABLE=1
mkdir "$TEMP/src"
cp -R web go.mod *.go "$TEMP/src/"
mkdir -p "$TEMP/skill/relay-handoff"
cp optional/relay-handoff/SKILL.md LICENSE "$TEMP/skill/relay-handoff/"
(cd "$TEMP/skill" && zip -Xq "$TEMP/relay-handoff.zip" relay-handoff/SKILL.md relay-handoff/LICENSE)
cp "$TEMP/relay-handoff.zip" "$DEST/"
cp README.md "$DEST/使用说明.md"
for arch in arm64 amd64; do
  (cd "$TEMP/src" && GOOS=darwin GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags '-s -w' -o "$TEMP/darwin-$arch" .)
done
app="$TEMP/macOS/WorkBuddy Relay.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp artwork/Relay.icns "$app/Contents/Resources/"
cp Info.plist "$app/Contents/"
plutil -lint "$app/Contents/Info.plist"
lipo -create "$TEMP/darwin-amd64" "$TEMP/darwin-arm64" -output "$app/Contents/MacOS/WorkBuddyRelay"
chmod 755 "$app/Contents/MacOS/WorkBuddyRelay"
codesign -f -s - "$app"
codesign --verify --deep --strict "$app"
for arch in amd64 arm64; do
  dst=Windows-x64
  if [[ "$arch" == arm64 ]]; then dst=Windows-ARM64; fi
  mkdir "$TEMP/$dst"
  rsrc -arch "$arch" -ico artwork/Relay.ico -manifest relay.manifest -o "$TEMP/src/icon_windows_${arch}.syso"
  (cd "$TEMP/src" && CGO_ENABLED=0 GOOS=windows GOARCH="$arch" go build -trimpath -buildvcs=false -ldflags '-s -w -H=windowsgui' -o "$TEMP/$dst/WorkBuddyRelay.exe" .)
done
for edition in macOS Windows-x64 Windows-ARM64;do
  name="WorkBuddyRelay-$VERSION-$edition.zip"
  cp "$TEMP/relay-handoff.zip" "$TEMP/$edition/"
  cp LICENSE THIRD_PARTY_NOTICES.txt "$TEMP/$edition/"
  cp README.md "$TEMP/$edition/使用说明.md"
  (cd "$TEMP/$edition";python3 - "$TEMP/$name" <<'PYZIP'
import sys,zipfile
from pathlib import Path
with zipfile.ZipFile(sys.argv[1],'w',zipfile.ZIP_DEFLATED,compresslevel=8) as z:
    for path in sorted(Path('.').rglob('*')):
        if path.is_file():
            z.write(path,path.as_posix())
PYZIP
  )
  cp "$TEMP/$name" "$DEST/"
done
ditto --norsrc --noextattr "$app" "$DEST/WorkBuddy Relay.app"
codesign --verify --deep --strict "$DEST/WorkBuddy Relay.app"
python3 - "$DEST/WorkBuddyRelay-$VERSION-Source.zip" <<'PYSRC'
import sys, zipfile
from pathlib import Path
files = [*Path('.').glob('*.go'),*(Path(n) for n in [
    "go.mod","README.md","LICENSE","THIRD_PARTY_NOTICES.txt",".gitignore","build.sh","verify.py","Info.plist","relay.manifest",
    "web/index.html","web/index.test.mjs","optional/relay-handoff/SKILL.md",
    "artwork/build.sh","artwork/Relay.icns","artwork/Relay.ico","artwork/draw.swift","artwork/preview.png"
])]
with zipfile.ZipFile(sys.argv[1],'w',zipfile.ZIP_DEFLATED) as archive:
    for path in sorted(files):
        archive.write(path,'WorkBuddyRelay/'+path.as_posix())
PYSRC
(cd "$DEST" && shasum -a 256 WorkBuddyRelay-*.zip relay-handoff.zip > SHA256SUMS.txt)
python3 verify.py "$DEST"
