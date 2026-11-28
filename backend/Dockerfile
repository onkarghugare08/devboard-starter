# syntax=docker/dockerfile:1
# ---- Stage 1: build a static Go binary ----
FROM golang:1.26-alpine AS builder

WORKDIR /src

# Dependencies first so this layer is cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
# CGO off → fully static binary that runs on a distroless "static" base.
# -trimpath and -s -w strip local paths and debug symbols (smaller, reproducible).
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/devboard-backend .

# ---- Stage 2: minimal runtime ----
# distroless/static: no shell, no package manager, no Go toolchain — just CA
# certs (needed for RDS TLS) and the binary. Runs as UID 65532 (nonroot).
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/devboard-backend /devboard-backend

USER nonroot:nonroot
EXPOSE 8080

ENTRYPOINT ["/devboard-backend"]
