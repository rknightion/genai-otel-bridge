# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# Pin the builder to the BUILD platform and cross-compile (Go, CGO_ENABLED=0,
# GOARCH=$TARGETARCH) — avoids QEMU-emulating the non-native arch build.
FROM --platform=$BUILDPLATFORM mirror.gcr.io/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .

# The binary compile and the third-party notices below are independent: BuildKit runs two stages that
# share a parent concurrently, so the notices no longer add their ~20 s to the compile's wall clock.
FROM builder AS compile
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath \
      -ldflags="-s -w -X github.com/rknightion/genai-otel-bridge/internal/version.Version=${VERSION}" \
      -o /genai-otel-bridge ./cmd/genai-otel-bridge

# Third-party notices (LICENSE + NOTICE texts of the linked modules) baked into /licenses/
# below. Runs once on the BUILDPLATFORM (not per target arch); pinned go-licenses. See
# scripts/notices.sh. Network is already required by `go mod download` above, so no new constraint.
FROM builder AS notices
ARG GO_LICENSES_VERSION=v2.0.1
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go install github.com/google/go-licenses/v2@${GO_LICENSES_VERSION} && \
    GO_LICENSES=go-licenses OUT=/build/THIRD_PARTY_NOTICES.md bash scripts/notices.sh

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=compile /genai-otel-bridge /genai-otel-bridge
# License compliance travels with the image (OCI /licenses convention): Apache-2.0 text + third-party notices.
COPY --from=notices /build/LICENSE /licenses/LICENSE
COPY --from=notices /build/THIRD_PARTY_NOTICES.md /licenses/THIRD_PARTY_NOTICES.md
LABEL org.opencontainers.image.licenses="Apache-2.0"
USER 65532:65532
EXPOSE 8080
# Exec form (no shell in distroless): reuses the binary's own shell-free -healthcheck probe mode
# (cmd/genai-otel-bridge/main.go) — gives plain `docker run`/compose/podman/EC2-Docker deployments a
# health signal. Kubernetes ignores image HEALTHCHECK (the Helm chart's liveness/readiness probes
# cover that path) and the ECS Terraform module sets its own task-def healthCheck, so this is purely
# for non-orchestrated docker/podman use.
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 CMD ["/genai-otel-bridge", "-healthcheck"]
ENTRYPOINT ["/genai-otel-bridge"]
