# pheandroid: the Android-to-browser bridge. adb (Apache-2.0) comes from Debian; the scrcpy server jar (Apache-2.0,
# https://github.com/Genymobile/scrcpy) is fetched at a pinned hash into /scrcpy-server.jar, so Install needs no download by hand.
# the page's stylesheet, from the Etesian design packages (GitHub Packages: the token comes in as a build secret)
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim@sha256:4b150b48b4116e2a22f2c39cc27025fbf4f153e2078fd3b14d159fdb5c7279da AS style
WORKDIR /web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN --mount=type=secret,id=github_packages_token,env=GITHUB_PACKAGES_TOKEN npm ci --no-audit --no-fund --ignore-scripts
COPY web/scripts/page-style.ts scripts/
RUN node --experimental-strip-types --no-warnings=ExperimentalWarning scripts/page-style.ts /page.css
FROM golang:1.26@sha256:670bb5aa5349ae03b8516764718486f4f16399134bdc9acd0c46a23f043ab05c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=style /page.css cmd/pheandroid/style/page.css
RUN CGO_ENABLED=0 go build -trimpath -o /pheandroid ./cmd/pheandroid
FROM debian:bookworm-slim@sha256:99c0b25c46d0214d5a2091092e7908907dcaecd6a962cde0ac700acee222b6f3
RUN apt-get update && apt-get install -y --no-install-recommends adb ca-certificates && rm -rf /var/lib/apt/lists/*
COPY --from=build /pheandroid /usr/local/bin/pheandroid
# the server runs inside Android, so one jar serves every architecture; its version must match PHE_ANDROID_SCRCPY_VERSION
ADD --checksum=sha256:764eb6f79811d5211fe9df341120882ba9994c7a61b897d7bf3fb662e53bc536 \
  https://github.com/Genymobile/scrcpy/releases/download/v5.0.1/scrcpy-server-v5.0.1 /scrcpy-server.jar
RUN chmod 0644 /scrcpy-server.jar
USER nobody
ENV HOME=/tmp
ENTRYPOINT ["/usr/local/bin/pheandroid"]
