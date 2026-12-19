# syntax=docker/dockerfile:1
# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# The build stage runs on the build platform and cross-compiles, so a
# multi-arch build (linux/amd64, linux/arm64) needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src

COPY go.mod go.sum* ./
RUN go mod download

COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN mkdir -p /out \
    && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
       go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
       -o /out/semantic-knx-viewer ./cmd/semantic-knx-viewer

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/semantic-knx-viewer /semantic-knx-viewer
EXPOSE 8091
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD ["/semantic-knx-viewer", "healthcheck"]
ENTRYPOINT ["/semantic-knx-viewer"]
