# --- Builder Stage ---
FROM golang:1.25-bookworm AS builder

# Install build dependencies for CGo (libcurl)
RUN apt-get update && apt-get install -y --no-install-recommends \
    build-essential \
    libcurl4-openssl-dev \
    git \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /build

# Copy module files first for dependency caching
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source code
COPY . .

# Build the crawler/scheduler binary
RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="-s -w" -o crawler main.go

# Build the api-server binary
RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="-s -w" -o api-server api/main.go


# --- Runtime Stage ---
FROM debian:bookworm-slim

# Install runtime library dependencies (libcurl, ca-certificates for HTTPS crawls, curl for health checks)
RUN apt-get update && apt-get install -y --no-install-recommends \
    libcurl4 \
    ca-certificates \
    curl \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# Copy binaries from the builder stage
COPY --from=builder /build/crawler /app/crawler
COPY --from=builder /build/api-server /app/api-server

# Copy static assets/templates and config files
COPY --from=builder /build/api/templates /app/api/templates
COPY --from=builder /build/site-index.yaml /app/site-index.yaml

# Set default environment file location or fallback
ENV PORT=8080
EXPOSE 8080

# Default command (can be overridden in docker-compose)
CMD ["/app/api-server"]
