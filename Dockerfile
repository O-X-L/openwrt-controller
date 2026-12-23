# The controller as one container, for real installations: the Go binary (HTTPS
# API + WebUI + embedded MQTT broker + background jobs) with the WebUI built in.
# See docs_dev/Install.md. Build from the repository root:
#
#   docker build --no-cache -t owrt-controller .
#
# (The dev stack keeps using server/backend/Dockerfile, which has no WebUI: there
# the Vite dev server serves it.)

FROM docker.io/library/node:24-alpine AS web

WORKDIR /src/server/frontend
COPY server/frontend/ ./
# package-lock.json and shadcn/ are git-ignored (scripts/dev/init_dev.sh creates them): use what the
# working tree has, else create them the same way
RUN if [ -f package-lock.json ]; then npm ci; else npm install; fi \
 && if [ ! -d shadcn ]; then npm run init-shadcn; fi \
 && npm run build

FROM docker.io/library/golang:1.27-alpine AS build
WORKDIR /src
COPY server/backend/go.mod server/backend/go.sum ./
RUN go mod download
COPY server/backend/ ./
COPY --from=web /src/server/backend/web/dist ./web/dist
# The version is read from server/backend/VERSION (kept in sync with CHANGELOG.md)
# and baked in via -ldflags, so it shows on /healthz and in the WebUI header.
RUN sh ./build.sh /out/controller

FROM docker.io/library/alpine:3.20
# the service user's UID (a build arg is scoped to its stage - it has to be declared here)
ARG UID=10000
RUN adduser -D -H -u "$UID" controllersvc \
  && mkdir -p /data/pki /var/www/openwrt_controller_repo \
  && chown -R controllersvc /data
COPY --from=build /out/controller /usr/local/bin/controller

# Everything the controller keeps lives in /data (database, PKI): mount a volume there.
# The PKI (root CA, sub-CA, server certificate) is created on the first start.
ENV OWC_WEB_LISTENER=0.0.0.0:8443 \
    OWC_TLS_ENABLED=true \
    OWC_MQTT_LISTENER=0.0.0.0:8883 \
    OWC_REPO_LISTENER=0.0.0.0:8444 \
    OWC_FIRMWARE_LISTENER=0.0.0.0:8445 \
    OWC_DEVICE_CONTROLLER_PORT=8883 \
    OWC_DB_DRIVER=sqlite \
    OWC_PATH_DATA=/data \
    OWC_PATH_APKREPO=/var/www/openwrt_controller_repo/ \
    OWC_CONTAINERIZED=1

EXPOSE 8443 8444 8445 8883
USER controllersvc
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s CMD nc -z 127.0.0.1 8443 || exit 1
ENTRYPOINT ["/usr/local/bin/controller"]
