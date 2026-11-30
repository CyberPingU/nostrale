FROM golang:1.25-bookworm AS builder

WORKDIR /src
COPY go.mod main.go ./

RUN go get github.com/fiatjaf/khatru \
    github.com/fiatjaf/eventstore/sqlite3 \
    github.com/nbd-wtf/go-nostr \
    && go mod tidy \
    && CGO_ENABLED=1 go build -ldflags="-s -w" -o /out/nostrale .

FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /out/nostrale /usr/local/bin/nostrale

RUN mkdir -p /data
VOLUME ["/data"]
EXPOSE 3334

ENTRYPOINT ["/usr/local/bin/nostrale"]
