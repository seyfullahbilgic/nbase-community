FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags='-s -w' -o /nbase .
FROM alpine:3.24
RUN apk upgrade --no-cache
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /nbase /usr/local/bin/nbase
USER 10001:10001
ENTRYPOINT ["nbase"]
