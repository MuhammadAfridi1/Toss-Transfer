#!/bin/sh
# Builds everything into "dist/Toss Transfer". Needs Go only; run from Git Bash or Linux.
set -e
cd "$(dirname "$0")"
export CGO_ENABLED=0
out="dist/Toss Transfer"
mkdir -p "$out/Windows" "$out/Linux"
go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --icon web/icon.png --manifest gui \
  --product-name "Toss Transfer" --file-description "Toss Transfer" --product-version 1.2.0.0 --file-version 1.2.0.0
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o "$out/Windows/Toss Transfer.exe" . &
p1=$!
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$out/Linux/toss-linux-x64" . &
p2=$!
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o "$out/Linux/toss-linux-arm64" . &
p3=$!
wait $p1; wait $p2; wait $p3
cp install-linux.sh "$out/Linux/" && cp web/icon.png "$out/Linux/toss.png"
cp readme/windows.txt "$out/Windows/README.txt" && cp readme/linux.txt "$out/Linux/README.txt"
