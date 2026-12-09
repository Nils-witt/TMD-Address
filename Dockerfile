# syntax=docker/dockerfile:1

# The UI is plain JS output, so it's built once on the builder's platform.
FROM --platform=$BUILDPLATFORM node:26-alpine AS ui
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY frontend/ ./
RUN npm run build

# The build stage runs natively on the builder's platform and cross-compiles
# for the target, so multi-platform builds never compile under emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=ui /src/frontend/dist ./frontend/dist
ARG TARGETOS TARGETARCH
# Build info shown in the web UI footer and at GET /api/version (.git is not
# in the context); the Docker workflow passes these.
ARG VERSION=dev COMMIT="" BUILD_TIME=""
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X nilswitt.dev/tmd-kit/buildinfo.Version=${VERSION} -X nilswitt.dev/tmd-kit/buildinfo.Commit=${COMMIT} -X nilswitt.dev/tmd-kit/buildinfo.BuildTime=${BUILD_TIME}" \
    -o /out/address ./cmd/address

FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.source="https://github.com/Nils-witt/TMD-Address"
COPY --from=build /out/address /address
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/address", "healthcheck"]
ENTRYPOINT ["/address"]
