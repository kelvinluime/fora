# Build stage
FROM golang:1.22 AS builder

# Install build dependencies for CGO (required for SQLite)
RUN apt-get update && apt-get install -y \
    gcc \
    libsqlite3-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# Copy go mod files
COPY go.mod go.sum go.work go.work.sum ./

# Download dependencies
RUN go mod download

# Copy source code
COPY . .

# Build the application with CGO enabled and headless tag (no systray/X11)
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=1 GOOS=linux go build -tags headless -o fora -ldflags="-w -s" .

# Runtime stage
FROM ubuntu:22.04

# Install runtime dependencies (headless mode - no X11/GTK needed)
RUN apt-get update && apt-get install -y \
    ca-certificates \
    libsqlite3-0 \
    && rm -rf /var/lib/apt/lists/*

# Create a non-root user
RUN groupadd -g 1000 fora && \
    useradd -u 1000 -g fora -m fora

# Create .fora directory for configuration and database
RUN mkdir -p /home/fora/.fora && \
    chown -R fora:fora /home/fora/.fora

WORKDIR /home/fora

# Copy binary from builder
COPY --from=builder /app/fora /usr/local/bin/fora

# Switch to non-root user
USER fora

# Set environment variable to help with terminal compatibility
ENV TERM=xterm-256color

# Run the fora TUI app directly
CMD ["fora"]
