# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
# go.sum may not exist (stdlib-only module), hence the glob.
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/arr-reaper ./cmd/arr-reaper

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/arr-reaper /arr-reaper
ENV STATE_FILE=/data/state.json
# /data must be writable by uid 65532 (chown 65532:65532 ./data on the host).
VOLUME /data
USER nonroot:nonroot
HEALTHCHECK --interval=5m --timeout=10s --start-period=1m CMD ["/arr-reaper","-healthcheck"]
ENTRYPOINT ["/arr-reaper"]
