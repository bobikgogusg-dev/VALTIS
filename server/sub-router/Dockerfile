FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY backend/protocols/aegis ./backend/protocols/aegis
COPY server/sub-router ./server/sub-router
RUN CGO_ENABLED=0 go build -o /out/valtis-sub-router ./server/sub-router

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/valtis-sub-router /usr/local/bin/valtis-sub-router
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/valtis-sub-router"]
