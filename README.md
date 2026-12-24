<img src="web/icon.png" width="96" alt="">

# Toss Transfer

Fast, private file sharing between Windows, Linux, Android and Mac over the same Wi-Fi or hotspot. No internet, account or cables needed. Send files to one device or a whole group, with encrypted transfers. The Windows and Linux versions also support Bluetooth.

## How to use it

1. Open Toss Transfer on both devices, on the same Wi-Fi or hotspot.
2. Choose files, or drop them into the window.
3. Tap a device. For a group, tap more devices or use **Send to all**.

The other person presses **Accept**. Received files go to `Downloads/Toss`.

## Install

| System | Requirements | Steps |
|---|---|---|
| Windows | 10 or 11, 64-bit | [Windows](readme/windows.txt) |
| Linux | 64-bit | [Linux](readme/linux.txt) |
| Android | 8 or newer, 64-bit | [Android](readme/android.txt) |
| Mac | macOS 13 or newer, not yet tested on a real Mac | [Mac](readme/mac.txt) |

## Build

You need [Go](https://go.dev/dl/). On Windows, run these in Git Bash. The results go to `dist/Toss Transfer`.

```sh
sh build.sh          # Windows and Linux
sh mac/build.sh      # Mac
sh android/build.sh  # Android; also needs JAVA_HOME and ANDROID_HOME
go test .            # tests
```

The first Android build creates `android/toss.keystore`. Keep it private and backed up: updates only install when signed with the same key.

## How it works

- Devices find each other with small broadcast messages on the local network.
- Files go directly from device to device over TLS 1.3, and each device is identified by its own certificate.
- Bluetooth uses the standard Object Push protocol.

## Author

Muhammad Saad Afridi, [@MuhammadAfridi1](https://github.com/MuhammadAfridi1)
