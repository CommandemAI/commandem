# Build a Linux commandem binary and run ONLY `registry serve` in a minimal
# image. The registry service is pure Go (net/http + file store) and
# cross-compiles clean to Linux; nothing macOS-specific runs here. It does NOT
# execute plugins -- it only stores + serves them -- so the runtime image needs
# no interpreters.
#
# TLS is terminated by the platform edge (Fly/Render/Azure/...); the registry
# speaks plain HTTP internally. The admin token arrives as
# POLARIS_REGISTRY_ADMIN_TOKEN (a platform secret); without it, moderation
# endpoints are DISABLED (a safe default: a tokenless public registry accepts
# submissions to the queue but no one can approve them, so nothing is ever
# installable).

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" \
    -o /out/commandem ./cmd/commandem

# distroless/static: no shell, no package manager, CA certs + tzdata only.
# Runs as root (uid 0) so the mounted /data volume is writable; running as
# nonroot needs a volume-ownership init step (see README, staged hardening).
FROM gcr.io/distroless/static-debian12
COPY --from=build /out/commandem /usr/local/bin/commandem
# Registry index lives here; mount a persistent volume for it.
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/commandem"]
# --trust-proxy makes the per-IP rate limiter read the real client IP from the
# edge proxy's header instead of the proxy's own address (see README).
CMD ["registry", "serve", "--listen", "0.0.0.0:8080", "--dir", "/data", "--rate", "30", "--trust-proxy"]
