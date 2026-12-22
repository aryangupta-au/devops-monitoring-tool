# syntax=docker/dockerfile:1

# --- Build stage -----------------------------------------------------
FROM golang:1.22-alpine AS build
WORKDIR /src

# No third-party dependencies, so the module download layer is just
# go.mod; copying it first still keeps rebuilds cache-friendly.
COPY go.mod ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
      -o /out/monitor ./cmd/monitor

# --- Runtime stage ---------------------------------------------------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates curl \
 && addgroup -S monitor && adduser -S monitor -G monitor
WORKDIR /app

COPY --from=build /out/monitor ./monitor
COPY config.example.json ./config.json
COPY scripts ./scripts

# History lives here; mount a volume to keep it across restarts.
RUN mkdir -p /app/data && chown -R monitor:monitor /app
USER monitor

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS http://127.0.0.1:8080/api/health || exit 1

ENTRYPOINT ["./monitor", "-config", "config.json"]
