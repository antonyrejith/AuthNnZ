# Builds the all-in-one portun binary and the portunctl operator CLI into a
# distroless, non-root image (plan 12 §1). Build from the repository root:
#
#   docker build -f deploy/docker/Dockerfile -t portun:dev .
#
# Every base image is pinned by tag and digest (D-15). There is no "# syntax"
# line: the frontend that ships with BuildKit is used, because a frontend
# image cannot be pinned without adding another digest to maintain.

FROM --platform=$BUILDPLATFORM golang:1.27.4-trixie@sha256:f18c3d73a184fb0582828510722e723b63a93f7188d11dd223d9be6f6880e65d AS build
WORKDIR /src
ENV GOFLAGS=-mod=readonly
COPY go.mod go.sum ./
# Behind a TLS-inspecting proxy, pass its CA to the module download:
#   docker build --secret id=cabundle,src=/path/to/ca-bundle.crt ...
# Without the secret the step uses the image's own trust store.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=secret,id=cabundle,target=/etc/ssl/certs/extra-ca.crt,required=false \
    go mod download
COPY . .
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
      -ldflags "-s -w -X github.com/antonyrejith/portun/internal/platform/version.version=${VERSION} -X github.com/antonyrejith/portun/internal/platform/version.commit=${COMMIT}" \
      -o /out/ ./cmd/portun ./cmd/portunctl
# The data directory, owned by the non-root user (UID 65532), for the audit
# spool, the local KMS file, the embedded NATS store and tenant exports. A
# distroless image has no shell to create it.
RUN mkdir -p /rootfs/var/lib/portun

FROM gcr.io/distroless/static-debian13:nonroot@sha256:aafe993665bf6200db38a02c11a9351e782a84b6a45e7f33b6695638c88e3931
COPY --from=build /out/portun /out/portunctl /
COPY --from=build --chown=65532:65532 /rootfs/var/lib/portun /var/lib/portun
ENV PORTUN_DATA_DIR=/var/lib/portun
VOLUME /var/lib/portun
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/portun"]
CMD ["serve"]
