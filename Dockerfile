# syntax=docker/dockerfile:1
# Build the sync server. The image has the server binary and its settings.

# Dependabot updates the pinned digests.
# The build runs on the CPU of the host and makes the binary for the image.
FROM --platform=$BUILDPLATFORM golang:1.27@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/ third_party/
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" \
    -o /out/keerelay-server ./cmd/keerelay-server \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
LABEL org.opencontainers.image.source=https://github.com/403-html/keerelay \
      org.opencontainers.image.description="KeeRelay sync server" \
      org.opencontainers.image.licenses=AGPL-3.0-or-later
COPY --from=build /out/keerelay-server /keerelay-server
COPY deploy/keerelay.yaml /etc/keerelay/keerelay.yaml
# A new named volume takes the owner of this directory.
COPY --from=build --chown=65532:65532 /out/data /data
ENV KEERELAY_CONFIG=/etc/keerelay/keerelay.yaml
VOLUME /data
EXPOSE 8443
HEALTHCHECK --interval=30s --timeout=10s --retries=3 CMD ["/keerelay-server", "health", \
    "-insecure", "-url", "https://127.0.0.1:8443/healthz"]
USER 65532:65532
ENTRYPOINT ["/keerelay-server"]
