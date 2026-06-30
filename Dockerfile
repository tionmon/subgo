FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/subgo ./cmd/subgo

FROM alpine:3.22

RUN addgroup -S subgo && adduser -S -G subgo subgo \
    && mkdir -p /data && chown subgo:subgo /data
COPY --from=builder /out/subgo /usr/local/bin/subgo

USER subgo
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/subgo"]
