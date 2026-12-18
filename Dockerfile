FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /freifunk-map .

FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
RUN apk add --no-cache ca-certificates && mkdir /data && chown 65532:65532 /data
COPY --from=build /freifunk-map /freifunk-map
COPY config.example.json /config.json
COPY config.federation.json /config.federation.json
# The caches are written to the working directory.
WORKDIR /data
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/freifunk-map"]
CMD ["/config.json"]
