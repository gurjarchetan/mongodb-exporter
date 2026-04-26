# ─── Stage 1: Build ──────────────────────────────────────────────────────────
FROM golang:1.21-alpine AS builder

WORKDIR /src

# Download modules first (cache layer)
COPY go.mod go.sum ./
RUN go mod download

# Build with optimisations + version info
COPY . .
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
      -ldflags="-s -w \
        -X main.version=${VERSION} \
        -X main.commit=${COMMIT} \
        -X main.date=${DATE}" \
      -o /bin/mongodb-exporter .

# ─── Stage 2: Runtime ────────────────────────────────────────────────────────
FROM gcr.io/distroless/static:nonroot

COPY --from=builder /bin/mongodb-exporter /mongodb-exporter

USER nonroot:nonroot
EXPOSE 9216

ENTRYPOINT ["/mongodb-exporter"]
