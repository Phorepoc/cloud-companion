# The Cloud Companion engine for the Phorepoc browser

`phewebengine_phecloud.dll` lets the Phorepoc browser show pages through Cloud Companion. It appears in the browser's
engine list as **Cloud Companion**. To set it up on a phone, see [docs/phorepoc-phone.md](../../docs/phorepoc-phone.md).

It is a plug-in (ECom implementation `0xE7016B21`) for the browser's engine interface `0xE7016B01`, defined in
`phewebengine.h`. It links only Mbed TLS, libpng, libjpeg and the Open C libraries.

| File | What it is |
|---|---|
| `phengine_phc.c` | the engine itself, built on the `phc` library (`../phc*.c`) and its TLS connection |
| `phewebengine_phecloud.cpp` | the plug-in wrapper, the log file (`C:\data\phecloud_trace.txt`) and the random-number source |
| `phewebengine_phecloud.rss` | the plug-in registration |
| `group/phewebengine_phecloud.mmp` | the build file |
| `font5x7.inc` | the small bitmap font for the setup screen (public domain) |

## How it works

- **Connection**: each page view has its own thread and its own TLS 1.3 connection to port 7400. The server's
  certificate must match the saved fingerprint. Calls from the browser never wait on the network; they only queue a
  request.
- **Settings** are in `C:\data\phecloud.ini`, one `key=value` per line: `host`, `port` (default 7400), `pin` (the
  certificate fingerprint), `code` (a one-time pairing code) and `name`. After pairing, the engine adds `dev` and `key`
  and removes `code`. With no `pin`, it trusts the first certificate it sees and saves its fingerprint.
- **Setup screen**: with no usable settings, or at the address `phecloud:setup`, the engine draws its own form for the
  server address and pairing code, then asks you to confirm the fingerprint.
- **Drawing**: the page arrives as tiles. The engine keeps them as received and decodes only the ones on screen, then
  draws the fixed parts of the page and the tap highlight on top.
- **Scrolling** uses the tiles it already has, so it needs no network. When you stop, it tells the server where you are,
  so more of the page can load.
- **Input**: a tap highlights the link or field at once and sends the tap to the server. Tapping a text field opens the
  browser's keyboard.
- **Dialogs**: page alerts, confirmations, prompts and password requests show as the browser's own dialogs.
- **Memory**: up to two views. When memory runs low, the engine drops decoded tiles first, then closes background views
  and reopens them when you return.

The engine offers scripts, TLS 1.3, page snapshots, suspending views and saving their state. It does not offer zoom, find
in page, downloads or private views.

## Building

The Phorepoc image builder builds it from `group/phewebengine_phecloud.mmp`, for x86 or ARM. The builder supplies the
browser's `phewebengine.h` and the Mbed TLS 3.6 (with TLS 1.3), libpng and libjpeg headers and libraries.
