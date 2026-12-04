# client: the phone-side code

This folder holds the code that runs on old phones and talks to Cloud Companion over the phone protocol (see
[docs/architecture.md](../docs/architecture.md)).

| Path | What it is |
|---|---|
| `phc.[ch]`, `phc_cbor.[ch]`, `phc_sha256.[ch]` | `phc`, the protocol library in plain C99. It uses no `malloc` and no system calls; the program using it supplies the network connection and decodes the images |
| `phc_mbedtls.[ch]` | a TLS 1.3 connection for `phc`, built on Mbed TLS 3.6 (not included here). It checks the server's certificate against the saved fingerprint |
| `engine/` | the Cloud Companion engine for the Phorepoc browser ([engine/README.md](engine/README.md)) |
| `smssync/` | `phesmssync`, which syncs a Phorepoc phone's text messages ([smssync/README.md](smssync/README.md)) |
| `test/` | the tests |

## Building and testing

```
make -C client all check fuzz                    # build, run the offline self-test, then again under ASan and UBSan
make -C client MBEDTLS=/path/to/mbedtls-3.6 all  # also build the TLS connection
sh client/test/run.sh                            # from the repo root, on a Docker host: everything, against a live server
```

`run.sh` downloads and builds Mbed TLS into `.deps/` the first time. It then starts a server and opens the same pages with
the Go test client (`cmd/phecloud-client`) and the C client, and checks that both get the same result. It also checks that
both refuse a server whose certificate has changed.
