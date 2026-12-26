Hamlib and libusb inside Avvio Stazione IU6CWS

The Radio panel starts "rigctld" as a separate program. These parts are not
covered by the PolyForm license of the app and keep their own licenses:

- rigctld, from Hamlib 4.7.2 (commit 40f63488fe0bd751b147f48d62fd217bf53713a0)
  GPL 2.0 or later for the program, LGPL 2.1 or later for the library.
  https://github.com/Hamlib/Hamlib
- libusb 1.0.27 - LGPL 2.1 or later. https://github.com/libusb/libusb

You may use, copy, modify and redistribute them, also commercially, under those
licenses, and replace them inside the app with your own builds.

The binaries are the ones built by the WSJT-X project (WSJT-X 3.3.0-beta14 for
macOS), only signed again. The complete corresponding source code is in
"Hamlib-4.7.2-libusb-1.0.27-sources.tar.gz", in the same release page as the app:
https://github.com/iu6cws/Ham-Radio-Station-Launcher/releases

SHA-256 of the original files:
9d5866e0dcc46c59d1c07da44341df50650a5b2009cfba56d06f7e64d12c555b  rigctld-wsjtx
22ed249bcae6b51190bcbbc6753f346d0dc8aad72bff5b0bf192a9f6127ba1ce  libusb-1.0.0.dylib
