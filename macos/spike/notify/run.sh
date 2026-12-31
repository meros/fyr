#!/usr/bin/env bash
# Builds the spike of decision 0057 and starts it (main.swift says what it does). Quit it from its menu; then
# delete "$app" and ~/Library/Logs/fyr-spike.log.
set -euo pipefail
cd "$(dirname "$0")"
app="$HOME/Applications/Fyr Spike.app"
rm -rf "$app" && mkdir -p "$app/Contents/MacOS"
swiftc -O main.swift -o "$app/Contents/MacOS/Spike"
cat >"$app/Contents/Info.plist" <<'P'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Fyr Spike</string><key>CFBundleIdentifier</key><string>fyr.app.spike</string>
<key>CFBundleExecutable</key><string>Spike</string><key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1</string><key>LSMinimumSystemVersion</key><string>13.0</string>
</dict></plist>
P
codesign --force -s - "$app"
open "$app" --args "$@"
echo "started; it writes to ~/Library/Logs/fyr-spike.log"
