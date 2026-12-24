#!/bin/sh
# Installs Toss Transfer.app and starts it. No password or developer tools needed.
set -e
here=$(cd "$(dirname "$0")" && pwd)
[ "$(uname -s)" = Darwin ] || { echo "This installer is for Mac only."; exit 1; }
[ "$(sw_vers -productVersion | cut -d. -f1)" -ge 13 ] || { echo "Toss Transfer needs macOS 13 or newer."; exit 1; }
[ -d "$here/Toss Transfer.app" ] || { echo "Toss Transfer.app must be in the same folder as this file."; exit 1; }
dest=/Applications
[ -w "$dest" ] || { dest=$HOME/Applications; mkdir -p "$dest"; }
app="$dest/Toss Transfer.app"
data="$HOME/Library/Application Support/Toss"
pkill -x toss 2>/dev/null && sleep 2 || true
rm -rf "$app"
cp -R "$here/Toss Transfer.app" "$app"
chmod 755 "$app/Contents/MacOS/toss"
# The app is not registered with Apple: clear the download mark and sign it for this Mac.
xattr -cr "$app"
codesign --force --sign - "$app"
rm -f "$data/instance" "$data/use-browser"
open "$app"
sleep 6
if ! pgrep -x toss >/dev/null; then
  echo "The Toss Transfer window did not start, so it will use your web browser instead."
  mkdir -p "$data" && : > "$data/use-browser"
  open "$app"
fi
echo "Toss Transfer is installed in $dest."
echo "If your Mac asks about the local network, incoming connections or Downloads, choose Allow."
