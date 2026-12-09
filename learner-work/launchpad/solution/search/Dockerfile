# Reference solution: learner-work/launchpad (search service).

# ── Stage 1: build ────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder
WORKDIR /app

# Dependency manifests first: this layer is reused until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /search-service

# ── Stage 2: runtime ──────────────────────────────────────────────────────────
FROM alpine:3.19
RUN apk --no-cache add ca-certificates \
    && addgroup -S apollo \
    && adduser -S -G apollo apollo
WORKDIR /app
COPY --from=builder --chown=apollo:apollo /search-service /app/search-service
EXPOSE 8083
USER apollo
# Exec form: the binary is PID 1 and receives SIGTERM from `docker stop`.
CMD ["/app/search-service"]
