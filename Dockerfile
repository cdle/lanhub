FROM golang:1.25-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/cdle/lanhub/internal/app.Version=${VERSION}" -o /out/lanhub ./cmd/lanhub

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && \
    addgroup -S lanhub && \
    adduser -S -G lanhub lanhub && \
    mkdir -p /data && \
    chown lanhub:lanhub /data
COPY --from=build /out/lanhub /usr/local/bin/lanhub
USER lanhub
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/lanhub"]
CMD ["-addr", "0.0.0.0:8080", "-config", "/data/sites.json"]
