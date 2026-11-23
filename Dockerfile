# =========================================================================
# Stage 1: Build Static Pure-Go Binary (CGO_ENABLED=0)
# =========================================================================
FROM golang:alpine AS builder

WORKDIR /app

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and embedded assets
COPY . .

# Compile static binary with stripped debug symbols (-s -w)
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /bin/database-manager \
    ./cmd/server

# =========================================================================
# Stage 2: Minimal & Secure Alpine Runtime
# =========================================================================
FROM alpine:3.20

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

# Copy binary from builder
COPY --from=builder /bin/database-manager /app/database-manager

# Default configuration environment variables
ENV APP_HOST="0.0.0.0" \
    APP_PORT="8080" \
    APP_DB_PATH="/app/data/app.db" \
    APP_DEMO_DB_PATH="/app/data/demo_store.db" \
    GIN_MODE="release"

# Expose HTTP port
EXPOSE 8080

# Persistent volume for SQLite app.db and demo database
VOLUME ["/app/data"]

# Healthcheck to verify the web server is responding
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/database-manager"]
