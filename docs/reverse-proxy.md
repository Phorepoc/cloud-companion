# Running Cloud Companion behind a reverse proxy

The web app listens on port **8080**, over plain HTTP. To use it from anywhere but the same machine, put a reverse proxy in
front of it. The proxy adds HTTPS, which passkeys need.

Phones use a different connection on port **7400**, which a web proxy can't carry. See [the end](#the-phone-port-7400).

## The one setting: `PHECLOUD_TRUSTED_PROXIES`

```
PHECLOUD_TRUSTED_PROXIES=172.18.0.0/16,10.0.0.5     # the proxy's address as Cloud Companion sees it
```

A proxy tells Cloud Companion the visitor's real address and the public web address in extra headers. Cloud Companion
only believes those headers from the addresses listed here.

- **Empty (the default):** no proxy is trusted and the headers are ignored. This is right when nothing sits in front.
- A request from a listed address is believed about the scheme (`https`), the host name and the visitor's address. From
  anywhere else the headers are ignored, so a visitor can't fake them.
- The headers read are `Forwarded`, `X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-For`, and Cloudflare's
  `CF-Visitor` and `CF-Connecting-IP`. Your proxy should **set** them, not pass on what the visitor sent.
- They set the passkeys' web address, the WebSocket check, and the visitor address for the log and for limiting wrong tries.
- `PHECLOUD_RP_ID` and `PHECLOUD_RP_ORIGINS` override the passkeys' name and address for unusual setups.

A passkey belongs to a **domain name**. Open Cloud Companion at a name like `https://cloud.example.org`, not at an IP
address, and keep that name: a different name needs new passkeys.

To check it works, `curl -s https://cloud.example.org/passkey/status` should answer with JSON.

## Caddy

```
cloud.example.org {
	reverse_proxy phecloud:8080
}
```

Caddy sets the headers itself. Trust Caddy's address. The `tls` compose profile and `deploy/Caddyfile*` set this up for
you.

## Traefik

In a dynamic configuration file:

```yaml
http:
  routers:  { phecloud: { rule: Host(`cloud.example.org`), entryPoints: [websecure], tls: {}, service: phecloud } }
  services: { phecloud: { loadBalancer: { servers: [ { url: "http://phecloud:8080" } ] } } }
```

Traefik sets the headers itself. Trust the address or network Traefik uses to reach Cloud Companion.

### With a Tailscale name (`*.ts.net`)

Give the machine a tailnet name (`tailscale up`, with MagicDNS and HTTPS turned on in Tailscale's admin console). Then
either:

- let Traefik fetch the certificate: `--certificatesresolvers.ts.tailscale=true`, and `tls: { certResolver: ts }` on the
  router. Traefik needs the host's `/var/run/tailscale/tailscaled.sock`; or
- make the certificate yourself with `tailscale cert host.tailnet-name.ts.net` (and renew it), and point Traefik at it:

  ```yaml
  tls:
    certificates:
      - certFile: /certs/host.tailnet-name.ts.net.crt
        keyFile:  /certs/host.tailnet-name.ts.net.key
  ```

The router rule is then `Host(`host.tailnet-name.ts.net`)`, and that name is what your devices on the tailnet use.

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

`cloudflared` runs next to Cloud Companion and connects out to Cloudflare, so you don't open any port. In the tunnel's
public hostname, send `cloud.example.org` to `http://phecloud:8080`. Trust the address `cloudflared` has on the Docker
network (`PHECLOUD_TRUSTED_PROXIES=<cloudflared ip>/32`). WebSockets work through the tunnel.

## The phone port (7400)

Phones talk to Cloud Companion over their own encrypted connection on port 7400, and check the server's exact certificate.
A web proxy can't carry it, and a proxy that unwraps the encryption would break that check. Instead, use one of these:

1. **A private network** between your phone and the server, like Tailscale or headscale. The phone connects to the
   server's private address on port 7400, and nothing is open to the internet. This is the simplest way.
2. **Pass the connection straight through:** open port 7400 on the server, or use a proxy that forwards it untouched
   (a Traefik `tcp` router with `tls: { passthrough: true }`, or nginx `stream` with `ssl_preread`).
3. **`cloudflared access tcp`** on a computer (not the phone) to reach a TCP service published through Cloudflare.
