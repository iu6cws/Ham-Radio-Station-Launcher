# Ham Radio Station Launcher (Avvio Stazione IU6CWS) — macOS & Windows

**Launch all your station software from one 3D radio front panel.** Twelve memory keys (M1–M12), your callsign in raised 3D letters, a UTC clock and your call scrolling in Morse code.

✨ **Made with AI Claude by IU6CWS**

![Station launcher](docs/screenshot.png)

## Features

- **12 memory keys** – each one opens an app, a file, a folder or a web page (QRZ.com, Home Assistant, your cluster…), with its real icon.
- **Status LEDs** – green when the app is running, red when it can't be found. Pressing the key of an open app brings it to the front.
- **Four ways to launch** – click the key, press `1`–`9`, `0` and the two keys after it, turn the VFO knob and press it, or use **Launch all** to start the whole station.
- **Easy to fill** – drag apps onto the panel, pick them with *Choose app…*, or type a path, an app name or a web address.
- **Station setup** – callsign (portable calls like `IU6CWS/P` too), operator name, QTH, locator, altitude, radio and antennas.
- **Three languages** – Italian, English and Romanian.
- **Open when the computer starts** and **Always on top** options.
- **☕ Buy me a Coffee** button (Ko-fi) next to Setup.
- **Private** – no accounts, no tracking: your keys and station data stay in small files on your computer.

![Station setup](docs/setup.png)

## Download

From the [Releases](../../releases) page:

- **macOS (Apple Silicon, macOS 13+)**: download `AvvioStazione-1.3.0-macOS-arm64.zip`, unzip it and drag **Avvio Stazione IU6CWS.app** to Applications.
  The app is not notarized. If macOS blocks it the first time, open *System Settings → Privacy & Security* and choose *Open Anyway* (or run `xattr -dr com.apple.quarantine "/Applications/Avvio Stazione IU6CWS.app"`).
- **Windows 10/11 x64**: download `AvvioStazione-1.3.0-Windows-x64.zip`, unzip it and run `Avvio Stazione IU6CWS.exe`. No installation needed.
  SmartScreen may warn because the program is not signed: choose *More info → Run anyway*. It needs the Microsoft WebView2 runtime, normally already installed.

## First steps

1. Press **Setup** (`⌘,` on Mac, `Ctrl+,` on Windows), choose your language and enter your callsign and QTH: the panel starts with the author's data.
2. Click an empty key and choose an app, or drag apps onto the panel.
3. Right-click a key to edit, move or remove it.

## Build from source

### macOS
Only the Apple Command Line Tools are needed (`xcode-select --install`).
```bash
./Compila.command
```
The app is created in `build/`, ad-hoc signed and opened.

### Windows (cross-compiles from Mac, Linux or Windows with Git Bash)
Needs a recent version of [Go](https://go.dev/dl/) (see `Windows/go.mod`).
```bash
bash Windows/Compila.sh
```
The `.exe` is created in `Windows/build/`.

## Project structure

| Path | Content |
|---|---|
| `Risorse/index.html` | The whole panel: graphics, knob, clock, Morse, languages (shared by both versions) |
| `Sorgenti/` | macOS app in Swift: window, launching, icons, login item |
| `Windows/` | Windows app in Go (Wails + WebView2) |
| `Test/` | Tests for links, saved keys and station data |
| `LEGGIMI.md` | Instructions in Italian |

Data is kept in `~/Library/Application Support/Avvio Stazione IU6CWS` on Mac and `%APPDATA%\Avvio Stazione IU6CWS` on Windows.

## Author

Damian, **IU6CWS** – Cupello (JN72ib), Italy. 73!

- 🌐 QRZ.com: [qrz.com/db/IU6CWS](https://www.qrz.com/db/IU6CWS)
- ▶️ YouTube: [Radio Station IU6CWS](https://www.youtube.com/@RadioStationIU6CWS)
- 💻 GitHub: [github.com/iu6cws](https://github.com/iu6cws)
- ☕ Ko-fi: [ko-fi.com/iu6cws](https://ko-fi.com/iu6cws)

## License

© 2026 Damian, IU6CWS (Cupello, Italy – JN72ib). PolyForm Noncommercial 1.0.0 – free for personal, amateur radio and other non-commercial use; commercial use only with the author's written permission. See [LICENSE](LICENSE) and [NOTICE.md](NOTICE.md).

App names and icons shown on the keys belong to their respective owners.

## Support
If you find this software useful, you can support its development with a voluntary tip (no goods or services are provided in exchange):

[![Support IU6CWS on Ko-fi](https://img.shields.io/badge/Ko--fi-Support%20IU6CWS-FF5E5B?logo=ko-fi&logoColor=white)](https://ko-fi.com/iu6cws)
