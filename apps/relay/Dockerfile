FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /relay .
FROM alpine:3.24
RUN apk upgrade --no-cache
RUN adduser -D -u 10001 relay
COPY --from=build /relay /relay
USER 10001:10001
EXPOSE 8091
ENTRYPOINT ["/relay"]
