#!/bin/sh
# Builds "Rovets Trainer.app" in the project folder, for the Mac it runs on.
set -eu
cd "$(dirname "$0")/../.."
app="Rovets Trainer.app"
new=$(mktemp -d)
mkdir -p "$new/Contents/MacOS" "$new/Contents/Resources"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$new/Contents/MacOS/rovets-trainer" ./cmd/rovets-trainer
cp packaging/mac/Info.plist "$new/Contents/Info.plist"
cp packaging/mac/icon.icns "$new/Contents/Resources/icon.icns"
chmod 755 "$new"
rm -rf "$app"
mv "$new" "$app"
codesign --force --sign - "$app"
echo "Built $app"
