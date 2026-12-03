FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /provisioner .
FROM docker:28.4.0-cli
COPY --from=build /provisioner /provisioner
EXPOSE 8092
ENTRYPOINT ["/provisioner"]
