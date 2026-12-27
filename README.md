<div align="center">

<img src="web/icon.png" width="112" alt="Toss Transfer icon">

# Toss Transfer

**Send files between Windows, Linux, Android and Mac over the same Wi-Fi or hotspot.**<br>
No internet, account or cables needed.

[![Latest version](https://img.shields.io/github/v/release/MuhammadAfridi1/Toss-Transfer?label=version&color=1b66c9)](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest)
[![MIT License](https://img.shields.io/badge/license-MIT-1c7a4c)](LICENSE)

### Download

[![Windows Setup](https://img.shields.io/badge/Windows-Setup-1b66c9?style=for-the-badge)](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Windows-Setup.exe)
[![Android](https://img.shields.io/badge/Android-Download-1c7a4c?style=for-the-badge)](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Android.apk)
[![Linux](https://img.shields.io/badge/Linux-Download-a65a12?style=for-the-badge)](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Linux.tar.gz)
[![Mac](https://img.shields.io/badge/Mac-Download-6445b5?style=for-the-badge)](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Mac.zip)

[Windows without installing](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Windows.exe)

[Install on Windows](#windows) · [Android](#android) · [Linux](#linux) · [Mac](#mac) · [How to use it](#how-to-use-it) · [Help](#help)

<img src="docs/computer.png" width="620" alt="Toss Transfer on a computer, sending three photos to nearby devices">

<img src="docs/phone.png" width="240" alt="Toss Transfer on a phone">&nbsp;&nbsp;<img src="docs/receive.png" width="240" alt="Accepting a file on a phone">

</div>

## Features

- **Finds nearby devices by itself.** No codes to type.
- **Sends to one device or a whole group.**
- **Any file type**, and whole folders from a computer. No size limit set by the app.
- **Encrypted** transfers that go directly from device to device.
- **You decide what to accept.** Nothing is saved until you press Accept, unless you choose to always accept.
- **Bluetooth** between Windows and Linux computers, for when there is no Wi-Fi.

## Install

### Windows

Windows 10 or 11, 64-bit.

1. **[Download Toss-Transfer-Windows-Setup.exe](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Windows-Setup.exe)**
2. Double-click it and follow the steps. No administrator password is needed.
3. If Windows shows "Windows protected your PC", click **More info**, then **Run anyway**. This appears because the app is not signed by a registered publisher.
4. Open **Toss Transfer** from your desktop or Start menu. If Windows asks about network access, click **Allow**.

**Prefer not to install?** [Download Toss-Transfer-Windows.exe](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Windows.exe) and double-click it. The app runs straight from that file.

### Android

Android 8 or newer, 64-bit.

1. On your phone, **[download Toss-Transfer-Android.apk](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Android.apk)**
2. Tap the downloaded file. If asked, allow your browser to install apps.
3. If Play Protect shows a warning, tap **More details**, then **Install anyway**. This appears because the app is not from the Play Store.
4. Open the app and allow storage and notifications.

> **Samsung phones:** if the install is blocked, turn off **Settings > Security and privacy > Auto Blocker**, install the app, then turn it back on.

### Linux

Any 64-bit desktop, Intel/AMD or ARM. Open a terminal and paste this:

```sh
curl -fL https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Linux.tar.gz | tar xz
sh Toss-Transfer-Linux/install-linux.sh
```

It installs for your user only, without a password. Afterwards, open **Toss Transfer** from your applications menu.

With Chrome, Chromium, Edge, Brave or Vivaldi installed, the app gets its own window. Otherwise it opens in your default browser.

### Mac

macOS 13 or newer, Apple Silicon or Intel. Open **Terminal** and paste this:

```sh
cd /tmp
curl -fLO https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/Toss-Transfer-Mac.zip
unzip -oq Toss-Transfer-Mac.zip
sh Toss-Transfer-mac/install-mac.sh
```

If your Mac asks about the local network, incoming connections or Downloads, choose **Allow**.

The app is not registered with Apple, so the installer clears the download warning and signs the app for your Mac.

## How to use it

**Send**

1. Open Toss Transfer on both devices. They must be on the same Wi-Fi or hotspot.
2. Choose your files. On a computer you can also drop them into the window.
3. Tap a device to send. Tap more devices, or **Send to all**, for a group.

**Receive**

1. Keep Toss Transfer open.
2. Press **Accept** when someone sends you files.
3. Find them under **Received files**, or in `Downloads/Toss`.

## Help

<details>
<summary><b>The other device does not appear</b></summary>

1. Check that Toss Transfer is open on both devices and that they use the same Wi-Fi.
2. On a computer, press **Can't see a device?**, then **Allow through firewall**.
3. Still nothing? Open **Settings** on the other device to see its address. Type that address under **Can't see a device?** and press **Connect**.
4. Guest, office and public Wi-Fi often keep devices apart. Connect both to a phone hotspot instead.

</details>

<details>
<summary><b>Can I send files to someone in another house?</b></summary>

No. Both devices must be on the same network, or paired nearby by Bluetooth.

</details>

<details>
<summary><b>How do I use Bluetooth?</b></summary>

Pair two Windows or Linux computers in their Bluetooth settings. The paired computer then appears in Toss Transfer. Bluetooth is much slower than Wi-Fi, and folders arrive as loose files. Android and Mac use Wi-Fi only.

</details>

<details>
<summary><b>How do I update or remove it?</b></summary>

To update, download the new version and follow the same steps.

| System | Remove |
|---|---|
| Windows | Settings > Apps > Toss Transfer > Uninstall. If you did not install it, delete the downloaded file |
| Android | Uninstall it like any other app |
| Linux | `rm -r ~/.local/share/toss ~/.local/share/applications/toss.desktop` |
| Mac | Move Toss Transfer from Applications to the Bin |

Received files are not removed.

</details>

<details>
<summary><b>Can I check that my download is genuine?</b></summary>

Compare its SHA-256 checksum with [SHA256SUMS.txt](https://github.com/MuhammadAfridi1/Toss-Transfer/releases/latest/download/SHA256SUMS.txt).

</details>

## Build from source

You need [Go](https://go.dev/dl/). On Windows, use Git Bash.

```sh
git clone https://github.com/MuhammadAfridi1/Toss-Transfer.git
cd Toss-Transfer
go test .            # run the tests
sh build.sh          # Windows and Linux
sh windows/build.sh  # Windows setup; needs Windows and Inno Setup
sh mac/build.sh      # Mac
sh android/build.sh  # Android; also set JAVA_HOME and ANDROID_HOME
```

The apps appear in `dist/Toss Transfer`. The first Android build creates your own signing key, `android/toss.keystore`. Keep it private and backed up.

## Contributing

Bug reports and ideas are welcome in [Issues](https://github.com/MuhammadAfridi1/Toss-Transfer/issues). Please include your system, its version and the exact message you saw. For code changes, open a pull request and run `go test .` first.

## Author and license

Made by **Muhammad Saad Afridi**, [@MuhammadAfridi1](https://github.com/MuhammadAfridi1). Released under the [MIT License](LICENSE).
