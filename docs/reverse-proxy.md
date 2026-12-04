# Configure a reverse proxy

The web app listens on port 8080 over plain HTTP. To use it from other machines, place a reverse proxy in front of it. The
proxy provides HTTPS, which passkeys require.

Phones use a separate connection on port 7400, which a web proxy cannot carry. See [Phone port 7400](#phone-port-7400).

## Trust the proxy

A reverse proxy passes the visitor's address and the public address of the site to Cloud Companion in request headers.
Cloud Companion accepts these headers only from the addresses in `PHECLOUD_TRUSTED_PROXIES`:

```
PHECLOUD_TRUSTED_PROXIES=172.18.0.0/16,10.0.0.5     # the proxy's address as Cloud Companion sees it
```

| Variable | Description |
|---|---|
| `PHECLOUD_TRUSTED_PROXIES` | Addresses or networks whose forwarding headers are accepted. Default: empty, so no proxy is trusted and the headers are ignored. Use the default when no proxy is in front of Cloud Companion. |
| `PHECLOUD_RP_ID`, `PHECLOUD_RP_ORIGINS` | Override the passkey domain and origins for non-standard setups. |

For requests from a trusted address, Cloud Companion uses the headers to determine the scheme (`https`), the host name and
the visitor's address. Requests from other addresses cannot set these values.

Cloud Companion reads `Forwarded`, `X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-For`, and Cloudflare's
`CF-Visitor` and `CF-Connecting-IP`. Configure your proxy to set these headers rather than forward the values the visitor
sent. The values determine the passkey origin, the WebSocket origin check, and the visitor address used in the log and for
rate-limiting failed attempts.

Passkeys are bound to a domain name. Open Cloud Companion at a domain name such as `https://cloud.example.org`, not at an
IP address. If you change the domain name, you must create new passkeys.

To check the configuration, run `curl -s https://cloud.example.org/passkey/status`. The response is JSON.

## Caddy

```
cloud.example.org {
	reverse_proxy phecloud:8080
}
```

Caddy sets the forwarding headers. Add Caddy's address to `PHECLOUD_TRUSTED_PROXIES`. The `tls` compose profile and
`deploy/Caddyfile*` provide this configuration.

## Traefik

Add the following to a dynamic configuration file:

```yaml
http:
  routers:  { phecloud: { rule: Host(`cloud.example.org`), entryPoints: [websecure], tls: {}, service: phecloud } }
  services: { phecloud: { loadBalancer: { servers: [ { url: "http://phecloud:8080" } ] } } }
```

Traefik sets the forwarding headers. Add the address or network that Traefik uses to reach Cloud Companion to
`PHECLOUD_TRUSTED_PROXIES`.

### Use a Tailscale name

1. Give the machine a tailnet name with `tailscale up`, and turn on MagicDNS and HTTPS in the Tailscale admin console.
2. Provide a certificate in one of these ways:
   - Let Traefik obtain the certificate. Set `--certificatesresolvers.ts.tailscale=true`, and add
     `tls: { certResolver: ts }` to the router. Traefik needs access to the host's `/var/run/tailscale/tailscaled.sock`.
   - Create the certificate with `tailscale cert host.tailnet-name.ts.net`, renew it as required, and configure Traefik
     to use it:

     ```yaml
     tls:
       certificates:
         - certFile: /certs/host.tailnet-name.ts.net.crt
           keyFile:  /certs/host.tailnet-name.ts.net.key
     ```

3. Set the router rule to ``Host(`host.tailnet-name.ts.net`)``. Your devices on the tailnet use this name.

## nginx

```
location / {
    proxy_pass http://phecloud:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $remote_addr;     # set, don't append, when nginx is the first proxy
    proxy_set_header Upgrade $http_upgrade;            # the WebSocket at /ws
    proxy_set_header Connection "upgrade";
    proxy_read_timeout 1h;
}
```

## Cloudflare Tunnel

`cloudflared` runs alongside Cloud Companion and makes an outbound connection to Cloudflare, so you do not need to open a
port.

1. In the tunnel's public hostname settings, route `cloud.example.org` to `http://phecloud:8080`.
2. Trust the address of `cloudflared` on the Docker network: `PHECLOUD_TRUSTED_PROXIES=<cloudflared ip>/32`.

WebSockets work through the tunnel.

## Phone port 7400

Phones connect to Cloud Companion over their own encrypted connection on port 7400 and verify the server's exact
certificate. A web proxy cannot carry this connection, and a proxy that terminates TLS breaks the certificate check. Use
one of these methods instead:

| Method | Description |
|---|---|
| Private network | Connect the phone and the server through a private network such as Tailscale or headscale. The phone connects to the server's private address on port 7400, and no port is exposed to the internet. This is the simplest method. |
| TCP passthrough | Open port 7400 on the server, or use a proxy that forwards the connection unchanged, such as a Traefik `tcp` router with `tls: { passthrough: true }` or nginx `stream` with `ssl_preread`. |
| `cloudflared access tcp` | Run it on a computer, not on the phone, to reach a TCP service published through Cloudflare. |
