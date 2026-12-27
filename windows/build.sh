#!/bin/sh
# Builds the Windows setup from the app that build.sh made. Run from Git Bash on
# Windows. Needs Inno Setup 6.3 or newer; set ISCC if it is in an unusual place.
set -e
cd "$(dirname "$0")"
for f in "$ISCC" "$LOCALAPPDATA/Programs/Inno Setup "*/ISCC.exe "$PROGRAMFILES/Inno Setup "*/ISCC.exe "/c/Program Files (x86)/Inno Setup "*/ISCC.exe; do
  [ -f "$f" ] && iscc=$f
done
[ -n "$iscc" ] || { echo "Inno Setup was not found. Get it from https://jrsoftware.org/isdl.php"; exit 1; }
"$iscc" setup.iss
