FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /gateway .
FROM alpine:3.24
RUN apk upgrade --no-cache
RUN adduser -D -u 10001 gateway
COPY --from=build /gateway /gateway
USER 10001:10001
EXPOSE 8081
ENTRYPOINT ["/gateway"]
