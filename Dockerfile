# syntax=docker/dockerfile:1.19
# check=skip=InvalidDefaultArgInFrom
# A no-default ARG in FROM is intentional: a missing GO_VERSION must fail the build.
# Multi-stage image: static binary, distroless nonroot, metadata in /app/version.txt.

ARG GO_VERSION
FROM golang:${GO_VERSION}-trixie AS builder

ARG GO_VERSION
ARG BIN
ARG BUILD_ID
ARG TARGETOS=linux
ARG TARGETARCH

RUN test -n "$GO_VERSION" || { echo "build-arg GO_VERSION is required" >&2; exit 1; }
RUN test -n "$BUILD_ID" || { echo "build-arg BUILD_ID is required" >&2; exit 1; }
RUN test -n "$BIN" || { echo "build-arg BIN is required" >&2; exit 1; }

WORKDIR /src

# go.sum sits beside go.mod so go mod download can verify the modules.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

ARG CI_COMMIT_SHORT_SHA
ARG CI_COMMIT_REF_NAME
ARG CI_COMMIT_TIMESTAMP
RUN test -n "$CI_COMMIT_SHORT_SHA" || { echo "build-arg CI_COMMIT_SHORT_SHA is required" >&2; exit 1; }
RUN test -n "$CI_COMMIT_REF_NAME" || { echo "build-arg CI_COMMIT_REF_NAME is required" >&2; exit 1; }
RUN test -n "$CI_COMMIT_TIMESTAMP" || { echo "build-arg CI_COMMIT_TIMESTAMP is required" >&2; exit 1; }

RUN test -d "./cmd/${BIN}" || { echo "unknown BIN: ${BIN}" >&2; exit 1; }
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    if [ -z "$TARGETARCH" ]; then TARGETARCH="$(go env GOARCH)"; fi && \
    V=service/internal/version && \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
    go build -trimpath -ldflags="-s -w -X ${V}.Build=${BUILD_ID} -X ${V}.Commit=${CI_COMMIT_SHORT_SHA} -X ${V}.Ref=${CI_COMMIT_REF_NAME} -X ${V}.BuiltAt=${CI_COMMIT_TIMESTAMP}" -o /out/service "./cmd/${BIN}"
# distroless/static has no dynamic loader. Fail the build if the binary is not static.
RUN if ldd /out/service >/dev/null 2>&1; then echo "/out/service is dynamically linked; CGO_ENABLED=0 did not reach go build" >&2; exit 1; fi

RUN printf 'version: %s\ntimestamp: %s\ncommitHash: %s\nbranch: %s\ngoVersion: %s\nbinary: %s\n' \
    "${BUILD_ID}" "${CI_COMMIT_TIMESTAMP}" "${CI_COMMIT_SHORT_SHA}" "${CI_COMMIT_REF_NAME}" "${GO_VERSION}" "${BIN}" > /out/version.txt

FROM gcr.io/distroless/static-debian13:nonroot AS final

WORKDIR /app
COPY --from=builder /out/service /service
COPY --from=builder /out/version.txt /app/version.txt

USER nonroot:nonroot

ENTRYPOINT ["/service"]
