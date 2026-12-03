# syntax=docker/dockerfile:1
FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=secret,id=proxy_ca if [ -f /run/secrets/proxy_ca ]; then export SSL_CERT_FILE=/run/secrets/proxy_ca; fi; go mod download
COPY *.go ./
COPY web/ ./web/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags='-s -w' -o /nbase-api .
FROM alpine:3.24
RUN apk upgrade --no-cache
RUN apk add --no-cache ca-certificates
RUN adduser -D -u 10001 app
USER app
COPY --from=build /nbase-api /nbase-api
EXPOSE 8080
ENTRYPOINT ["/nbase-api"]
