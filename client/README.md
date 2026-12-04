# Phone client

This folder contains the code that runs on older phones and communicates with Cloud Companion over the phone protocol.
For the protocol, see [How Cloud Companion works](../docs/architecture.md).

## Components

| Path | Description |
|---|---|
| `phc.[ch]`, `phc_cbor.[ch]`, `phc_sha256.[ch]` | `phc`, the protocol library, in plain C99. It uses no `malloc` and no system calls; the calling program provides the network connection and decodes the images. |
| `phc_mbedtls.[ch]` | A TLS 1.3 connection for `phc`, built on Mbed TLS 3.6 (not included). It checks the server certificate against the saved fingerprint. |
| `engine/` | The Cloud Companion engine for the Phorepoc browser. See [engine/README.md](engine/README.md). |
| `smssync/` | `phesmssync`, which syncs a Phorepoc phone's text messages. See [smssync/README.md](smssync/README.md). |
| `test/` | Tests. |

## Build and test

```
make -C client all check fuzz                    # build, run the offline self-test, then again under ASan and UBSan
make -C client MBEDTLS=/path/to/mbedtls-3.6 all  # also build the TLS connection
sh client/test/run.sh                            # from the repo root, on a Docker host: everything, against a live server
```

On first use, `run.sh` downloads Mbed TLS and builds it into `.deps/`. It then starts a server, opens the same pages with
the Go test client (`cmd/phecloud-client`) and the C client, and checks that both produce the same result. It also checks
that both clients refuse a server whose certificate has changed.
