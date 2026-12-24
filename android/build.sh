#!/bin/sh
# Builds Toss-Transfer.apk (Git Bash or Linux). Needs Go, JAVA_HOME (JDK 17+) and
# ANDROID_HOME with platforms;android-34 and any build-tools (Android Studio has both).
# Extra argument "test" also packs an x86_64 engine for the emulator.
# Keep android/toss.keystore: updates only install when signed with the same key.
set -e
cd "$(dirname "$0")"
bt=$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1) jar=$ANDROID_HOME/platforms/android-34/android.jar j=$JAVA_HOME/bin
aapt2=$(ls "$bt"/aapt2* | head -1) zipalign=$(ls "$bt"/zipalign* | head -1)
b=../dist/android out="../dist/Toss Transfer/Android/Toss-Transfer.apk"
[ "$1" = test ] && out=../dist/android-test.apk
mkdir -p "../dist/Toss Transfer/Android" && cp ../readme/android.txt "../dist/Toss Transfer/Android/README.txt"
rm -rf $b && mkdir -p $b/classes $b/lib/arm64-v8a
mkdir -p res/drawable && cp ../web/icon-512.png res/drawable/icon_art.png
(cd .. && CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/android/lib/arm64-v8a/libtoss.so .)
if [ "$1" = test ]; then
  mkdir -p $b/lib/x86_64 # aligned for emulators with 16 KB pages
  (cd .. && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -R 0x10000 -T 0x411000" -o dist/android/lib/x86_64/libtoss.so .)
fi
"$aapt2" compile --dir res -o $b/res.zip
"$aapt2" link -o $b/base.apk -I "$jar" --manifest AndroidManifest.xml $b/res.zip
"$j/javac" -Xlint:-options -nowarn --release 11 -cp "$jar" -d $b/classes src/app/toss/*.java
"$j/java" -cp "$bt/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 26 --lib "$jar" --output $b $(find $b/classes -name '*.class' | sed 's/\$/$/')
(cd $b && "$j/jar" uf base.apk classes.dex lib)
"$zipalign" -f -p 4 $b/base.apk $b/aligned.apk
[ -f toss.keystore ] || "$j/keytool" -genkeypair -keystore toss.keystore -storepass tossapp -alias toss -keyalg RSA -keysize 3072 -validity 20000 -dname CN=Toss
"$j/java" -jar "$bt/lib/apksigner.jar" sign --ks toss.keystore --ks-pass pass:tossapp --out "$out" $b/aligned.apk
rm -rf $b "$out.idsig"
