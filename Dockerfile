FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/gophkeeper-server ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates && adduser -D -H -u 10001 gophkeeper
COPY --from=builder /out/gophkeeper-server /usr/local/bin/gophkeeper-server
USER gophkeeper
EXPOSE 3200
ENTRYPOINT ["/usr/local/bin/gophkeeper-server"]
