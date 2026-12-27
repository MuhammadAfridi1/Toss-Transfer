#!/bin/sh
# Collects the finished builds as download files in dist/release.
# Run after build.sh, windows/build.sh, mac/build.sh and android/build.sh.
set -e
cd "$(dirname "$0")"
in="dist/Toss Transfer" out=dist/release
rm -rf $out && mkdir -p $out/Toss-Transfer-Linux
cp "$in/Windows/Toss-Transfer-Setup.exe" $out/Toss-Transfer-Windows-Setup.exe
cp "$in/Windows/Toss Transfer.exe" $out/Toss-Transfer-Windows.exe
cp "$in/Android/Toss-Transfer.apk" $out/Toss-Transfer-Android.apk
cp "$in/Mac/Toss-Transfer-mac.zip" $out/Toss-Transfer-Mac.zip
cp "$in/Linux/"* $out/Toss-Transfer-Linux/
tar -C $out --owner=0 --group=0 --mode=755 -czf $out/Toss-Transfer-Linux.tar.gz Toss-Transfer-Linux
rm -r $out/Toss-Transfer-Linux
cd $out && sha256sum Toss-Transfer-* > SHA256SUMS.txt
