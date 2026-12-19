# ---- Build stage ----
# Pin the builder to the native build platform so cross-arch builds (e.g.
# linux/arm64) compile with Go's own cross-compiler instead of emulating the
# whole toolchain under QEMU. CGO is off, so cross-compilation is free.
# Base images are pinned by digest (the multi-arch index), so a rebuild uses
# the same bytes; Dependabot's docker updater moves tag and digest together.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS builder

RUN apk add --no-cache ca-certificates

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
# The release passes the commit time (not the clock) for reproducible builds.
ARG BUILD_TIME=unknown
# Populated by buildx from the target platform.
ARG TARGETOS
ARG TARGETARCH

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X github.com/yeasy/mdpress/cmd.Version=${VERSION} -X github.com/yeasy/mdpress/cmd.BuildTime=${BUILD_TIME}" \
    -o /usr/local/bin/mdpress .

# ---- Minimal image (HTML, site, ePub — no PDF) ----
FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS minimal

RUN apk add --no-cache ca-certificates

# Run as non-root user for security best practices.
RUN addgroup -S mdpress && adduser -S mdpress -G mdpress

COPY --from=builder /usr/local/bin/mdpress /usr/local/bin/mdpress

# Default working directory for mounted book sources.
WORKDIR /book
RUN chown mdpress:mdpress /book

USER mdpress

ENTRYPOINT ["mdpress"]
CMD ["--help"]

# ---- Full image (all formats including PDF via Chromium) ----
FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS full

RUN apk add --no-cache \
    ca-certificates \
    chromium \
    font-noto \
    font-noto-cjk \
    font-noto-emoji

# Tell mdpress where to find Chromium for PDF rendering.
ENV MDPRESS_CHROME_PATH=/usr/bin/chromium-browser

# Run as non-root user for security best practices.
RUN addgroup -S mdpress && adduser -S mdpress -G mdpress

COPY --from=builder /usr/local/bin/mdpress /usr/local/bin/mdpress

WORKDIR /book
RUN chown mdpress:mdpress /book

USER mdpress

ENTRYPOINT ["mdpress"]
CMD ["--help"]
