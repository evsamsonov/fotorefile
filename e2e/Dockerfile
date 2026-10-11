# Local e2e runner. CI runs the same tests natively without Docker.
# Build targets: native (no exiftool), exiftool (full coverage).
#
# Modules are vendored on the host (make e2e). Downloading them in this
# stage stalls: proxy.golang.org answers, then the zip redirect to
# storage.googleapis.com never finishes inside Docker Desktop.

FROM golang:1.27.2 AS build
WORKDIR /src
COPY . .
ENV GOFLAGS=-mod=vendor
RUN CGO_ENABLED=0 go build -o /out/fotorefile ./cmd/fotorefile \
	&& CGO_ENABLED=0 go test -c -tags e2e -o /out/e2e.test ./e2e

FROM debian:stable-slim AS native
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd --create-home --uid 1000 tester
WORKDIR /app
COPY --from=build /out/fotorefile /out/e2e.test ./
COPY e2e/features ./features
COPY testdata ./testdata
RUN chown -R tester:tester /app
USER tester
ENV FOTOREFILE_BIN=/app/fotorefile \
	FOTOREFILE_MODULE_ROOT=/app \
	GODOG_TAGS=~@exiftool \
	E2E_SMALL_DISK=/small \
	HOME=/home/tester
ENTRYPOINT ["/app/e2e.test", "-test.v"]

FROM native AS exiftool
USER root
RUN apt-get update \
	&& apt-get install -y --no-install-recommends libimage-exiftool-perl \
	&& rm -rf /var/lib/apt/lists/*
USER tester
ENV GODOG_TAGS=
