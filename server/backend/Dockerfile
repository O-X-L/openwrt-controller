FROM docker.io/library/golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The version is read from VERSION (kept in sync with CHANGELOG.md) and baked in
# via -ldflags, so it shows on /healthz and in the WebUI header.
RUN bash ./build.sh /out/controller

FROM docker.io/library/alpine:3.20
ENV OWC_CONTAINERIZED=1
RUN adduser -D -H -u 10001 controllersvc
COPY --from=build /out/controller /usr/local/bin/controller
USER controllersvc
ENTRYPOINT ["/usr/local/bin/controller"]
