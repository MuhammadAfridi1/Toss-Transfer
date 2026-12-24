#!/bin/sh
# Installs Toss Transfer for the current user (no root needed) and starts it.
set -e
here=$(cd "$(dirname "$0")" && pwd)
case $(uname -m) in
  x86_64) bin=toss-linux-x64 ;;
  aarch64|arm64) bin=toss-linux-arm64 ;;
  *) echo "Toss Transfer does not support this processor: $(uname -m)"; exit 1 ;;
esac
data=${XDG_DATA_HOME:-$HOME/.local/share}
app=$data/toss
mkdir -p "$app" "$data/applications"
cp "$here/$bin" "$app/toss.new"
chmod 755 "$app/toss.new"
mv -f "$app/toss.new" "$app/toss"
cp "$here/toss.png" "$app/toss.png"
cat > "$data/applications/toss.desktop" <<END
[Desktop Entry]
Type=Application
Name=Toss Transfer
Comment=Send files between computers
Exec="$app/toss"
Icon=$app/toss.png
Categories=Network;FileTransfer;
END
echo "Toss Transfer is installed. You can also start it from your applications menu."
[ "$1" = --no-start ] || nohup "$app/toss" >/dev/null 2>&1 &
