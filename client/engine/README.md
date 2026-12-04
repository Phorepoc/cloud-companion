# Cloud Companion engine for the Phorepoc browser

`phewebengine_phecloud.dll` lets the Phorepoc browser display pages through Cloud Companion. It appears in the browser's
engine list as **Cloud Companion**. To set it up on a phone, see
[Use Cloud Companion from a Phorepoc phone](../../docs/phorepoc-phone.md).

The engine is an ECom plug-in (implementation `0xE7016B21`) for the browser's engine interface `0xE7016B01`, which is
defined in `phewebengine.h`. It links only Mbed TLS, libpng, libjpeg and the Open C libraries.

## Files

| File | Description |
|---|---|
| `phengine_phc.c` | The engine, built on the `phc` library (`../phc*.c`) and its TLS connection. |
| `phewebengine_phecloud.cpp` | The plug-in wrapper, the log file (`C:\data\phecloud_trace.txt`) and the random-number source. |
| `phewebengine_phecloud.rss` | The plug-in registration. |
| `group/phewebengine_phecloud.mmp` | The build file. |
| `font5x7.inc` | The bitmap font for the setup screen (public domain). |

## Behaviour

| Area | Description |
|---|---|
| Connection | Each page view has its own thread and its own TLS 1.3 connection to port 7400. The server certificate must match the saved fingerprint. Calls from the browser never block on the network; they only queue a request. |
| Settings | Stored in `C:\data\phecloud.ini`, one `key=value` per line: `host`, `port` (default: 7400), `pin` (the certificate fingerprint), `code` (a one-time pairing code) and `name`. After pairing, the engine adds `dev` and `key` and removes `code`. If `pin` is missing, the engine trusts the first certificate it receives and saves its fingerprint. |
| Setup screen | If the settings are missing or unusable, or at the address `phecloud:setup`, the engine draws its own form for the server address and pairing code, then asks you to confirm the fingerprint. |
| Drawing | The page arrives as tiles. The engine stores them as received and decodes only the visible ones, then draws the fixed parts of the page and the tap highlight on top. |
| Scrolling | Uses the tiles already received, without network access. When scrolling stops, the engine reports the position to the server so that more of the page can load. |
| Input | A tap highlights the link or field immediately and sends the tap to the server. Tapping a text field opens the browser's keyboard. |
| Dialogs | Page alerts, confirmations, prompts and password requests appear as the browser's own dialogs. |
| Memory | Up to two views. When memory is low, the engine first discards decoded tiles, then closes background views and reopens them when you return to them. |

The engine supports scripts, TLS 1.3, page snapshots, suspending views and saving their state. It does not support zoom,
find in page, downloads or private views.

## Build

The Phorepoc image builder builds the engine from `group/phewebengine_phecloud.mmp`, for x86 or ARM. The builder
provides the browser's `phewebengine.h` and the headers and libraries for Mbed TLS 3.6 (with TLS 1.3), libpng and
libjpeg.
