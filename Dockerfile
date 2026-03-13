# syntax=docker/dockerfile:1

# ── Stage 1: Build ────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /workspace

# Use the official Go module proxy — avoids direct VCS access entirely
ENV GOPROXY=https://proxy.golang.org,direct
ENV GONOSUMDB=*
ENV GOFLAGS=-mod=mod

# Copy only the module file first (no go.sum needed)
COPY go.mod ./

# Copy source before tidy so tidy can infer all imports
COPY api/      api/
COPY cmd/      cmd/
COPY internal/ internal/

# go mod tidy downloads everything via proxy (no git credentials needed)
# then builds a fully static binary
RUN go mod tidy && \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -a -ldflags="-s -w" \
    -o manager ./cmd/main.go

# ── Stage 2: Runtime ──────────────────────────────────────────────────────────
FROM alpine:3.19

RUN apk add --no-cache ca-certificates && \
    addgroup -g 65532 nonroot && \
    adduser  -u 65532 -G nonroot -s /sbin/nologin -D nonroot

WORKDIR /

COPY --from=builder /workspace/manager /manager

USER 65532:65532

ENTRYPOINT ["/manager"]
