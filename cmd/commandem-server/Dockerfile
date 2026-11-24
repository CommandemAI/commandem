# Commandem Server (PREVIEW) container image.
#
# Build from the repository root:
#   docker build -f cmd/commandem-server/Dockerfile -t commandem-server .
#
# Run with a read-only root filesystem; only the /data volume is writable:
#   docker run --read-only --cap-drop ALL --security-opt no-new-privileges \
#     -v commandem-data:/data -p 8080:8080 --env-file team.env commandem-server
#
# The image defaults to team mode behind one TLS-terminating proxy. It still
# refuses to start until the required settings are given (docs/server-deploy.md).

FROM golang:1.27 AS build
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
FROM gcr.io/distroless/static-debian12:nonroot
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
