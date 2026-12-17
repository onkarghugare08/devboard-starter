# syntax=docker/dockerfile:1

# ---- Stage 1: build a static binary ----
FROM golang:1.27-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Static, stripped binary: no libc needed at runtime, no local paths baked in.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/devboard-backend .

# ---- Stage 2: distroless runtime ----
# No shell, no package manager, no compiler: only the binary and CA certs.
# The :nonroot tag runs as UID 65532.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/devboard-backend /devboard-backend

USER 65532:65532
EXPOSE 8080

ENTRYPOINT ["/devboard-backend"]
