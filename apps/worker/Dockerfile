FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /worker .
FROM alpine:3.24
RUN apk upgrade --no-cache
COPY --from=build /worker /worker
EXPOSE 8090
ENTRYPOINT ["/worker"]
