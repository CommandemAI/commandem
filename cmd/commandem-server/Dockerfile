# Commandem Server (PREVIEW) container image.
#
# Build from the repository root:
#   docker build -f cmd/commandem-server/Dockerfile -t commandem-server .
#
# Run with a read-only root filesystem; only the /data volume is writable:
#   docker run --read-only --cap-drop ALL --security-opt no-new-privileges \
#     -v commandem-data:/data -p 127.0.0.1:8080:8080 --env-file docker.env commandem-server
#
# The image defaults to team mode behind one TLS-terminating proxy. It still
# refuses to start until the required settings are given (docs/server-deploy.md).

# Both base images are pinned by digest (the multi-platform index, looked up
# 2026-11-24), so a rebuild cannot pick up a different base unnoticed. To
# move to a newer base, look the digest up and change it here:
#   docker buildx imagetools inspect golang:1.27
#   docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot
FROM golang:1.27@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/commandem-server ./cmd/commandem-server
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/commandem-server ./cmd/commandem-server
# An empty data directory owned by the runtime user, so a fresh named volume
# mounted at /data starts writable without the process ever being root.
RUN mkdir -p /out/data && chown 65532:65532 /out/data && chmod 0700 /out/data

# distroless/static: no shell, no package manager, CA certificates included
# (needed to reach the OIDC issuer over https). "nonroot" is uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/commandem-server /commandem-server
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
VOLUME ["/data"]
EXPOSE 8080
ENV COMMANDEM_SERVER_MODE=team \
    COMMANDEM_SERVER_DATA_DIR=/data \
    COMMANDEM_SERVER_LISTEN=0.0.0.0:8080 \
    COMMANDEM_SERVER_BEHIND_PROXY=true
ENTRYPOINT ["/commandem-server"]
