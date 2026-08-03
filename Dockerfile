# Build stage
FROM golang:1.25-alpine AS builder

# Install build dependencies for CGo (libcurl) and git
RUN apk add --no-cache git ca-certificates build-base curl-dev

WORKDIR /app

# Copy dependency files first for better caching
COPY go.mod go.sum* ./
RUN go mod download

# Copy the rest of the source code
COPY . .

# Build the application binaries
RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="-s -w" -o /app/api-server ./cmd/api/main.go
RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="-s -w" -o /app/crawler ./cmd/crawler/main.go

# Final stage: minimal runtime image
FROM alpine:3.19

# Install runtime dependencies (libcurl, certificates, and curl for healthchecks)
RUN apk add --no-cache ca-certificates tzdata curl libcurl

WORKDIR /app

# Copy the binaries from the builder stage
COPY --from=builder /app/api-server .
COPY --from=builder /app/crawler .

# Copy static assets/templates and config files
COPY --from=builder /app/internal/server/templates ./internal/server/templates
COPY --from=builder /app/site-index.yaml .

# Expose the application port
EXPOSE 8080

# Default command
CMD ["./api-server"]
