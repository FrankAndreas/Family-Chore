# Stage 1: build the binary (cgo: SQLite, and libvips for the family hub's pictures package)
FROM golang:1.27.5-trixie AS build

RUN apt-get update \
    && apt-get install -y --no-install-recommends libvips-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /backend ./cmd/backend

# Stage 2: runtime image with only the libvips runtime libraries and the binary
FROM debian:trixie-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends libvips42t64 ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Non-root user (999:999, as the Python image's) and the folders mounted as volumes.
# Compose can run the container as another user instead (PUID/PGID, see README_DOCKER.md).
RUN groupadd -r -g 999 appgroup && useradd -r -u 999 -g appgroup appuser && \
    mkdir -p /app/data /app/uploads /app/backups && chown -R appuser:appgroup /app

COPY --from=build /backend /usr/local/bin/backend

WORKDIR /app
# glibc's malloc: at most two arenas (instead of eight per core), so freed C memory (libvips) isn't kept in many
ENV MALLOC_ARENA_MAX=2
# libvips opens a file by what it holds, not by its name: an SVG or a PDF named .jpg would reach librsvg or poppler.
# This refuses every loader that isn't meant for untrusted files (JPEG, PNG, HEIC and the like stay).
ENV VIPS_BLOCK_UNTRUSTED=1
USER appuser

EXPOSE 8000

# No HEALTHCHECK here: compose decides ("backend healthcheck" answers it)
ENTRYPOINT ["backend"]
CMD ["serve"]
