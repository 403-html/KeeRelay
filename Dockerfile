# syntax=docker/dockerfile:1
# Build the sync server. The image has the server binary only.

FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/ third_party/
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
    -o /out/keerelay-server ./cmd/keerelay-server \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/keerelay-server /keerelay-server
# A new named volume takes the owner of this directory.
COPY --from=build --chown=65532:65532 /out/data /data
ENV KEERELAY_CONFIG=/etc/keerelay/keerelay.yaml
VOLUME /data
EXPOSE 8443
USER 65532:65532
ENTRYPOINT ["/keerelay-server"]
