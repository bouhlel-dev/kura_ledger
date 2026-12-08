# syntax=docker/dockerfile:1

# Kura's Go image. It carries both binaries because the API and the worker share
# every dependency; Compose selects which one to run with `command`.

# --- build ------------------------------------------------------------------
FROM golang:1.27-alpine AS build
WORKDIR /src

# Download modules first so a source-only change does not re-download them.
COPY go.mod go.sum ./
RUN go mod download

# The migrations package is embedded into the binaries (go:embed), so it is
# part of the build, not a runtime volume.
COPY api ./api
COPY migrations ./migrations

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/kura-api ./api/cmd/kura-api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/kura-worker ./api/cmd/kura-worker

# --- runtime ----------------------------------------------------------------
FROM alpine:3.22

# ca-certificates is required for outbound HTTPS webhooks; tzdata keeps log
# timestamps and reconciliation cut-offs sane.
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 kura \
 && adduser -S -u 10001 -G kura kura

COPY --from=build /out/kura-api /usr/local/bin/kura-api
COPY --from=build /out/kura-worker /usr/local/bin/kura-worker

USER kura
EXPOSE 8080 9091

# The worker overrides this with `command: ["/usr/local/bin/kura-worker"]`.
CMD ["/usr/local/bin/kura-api"]
