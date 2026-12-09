# Metrics app: Prometheus metrics and structured access logs for training.
#
# The repository CI passes VERSION and SOURCE_DATE_EPOCH as build-args
# (pass-build-metadata in .github/workflows/generic-docker-build.yml).
#
# VERSION is declared before the first FROM (global scope) so both stages can
# use it. An ARG declared before a FROM must be re-declared inside a stage to
# be visible there, hence the bare "ARG VERSION" lines below.
ARG VERSION=dev

FROM docker.io/library/golang:1.27-alpine AS builder

ARG VERSION
# Timestamp of the built commit: stable across rebuilds, it keeps the build
# cache effective. BuildKit also uses it as the image creation date.
ARG SOURCE_DATE_EPOCH

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION} -X main.buildDate=${SOURCE_DATE_EPOCH:-unknown}" \
    -o /app .

FROM scratch
ARG VERSION

LABEL org.opencontainers.image.title="Metrics App"
LABEL org.opencontainers.image.authors="Joseph Page <josephpage@users.noreply.github.com>, Yannig Perré <yannig.perre@octo.com>"
LABEL org.opencontainers.image.description="Demo application exposing Prometheus metrics and structured access logs for OCTO training sessions"
LABEL org.opencontainers.image.url="https://www.octo.academy"
LABEL org.opencontainers.image.vendor="OCTO Technology"
LABEL org.opencontainers.image.source="https://github.com/octo-technology/docker-images/tree/main/metrics-app"
LABEL org.opencontainers.image.licenses="MIT"
LABEL org.opencontainers.image.version="${VERSION}"
LABEL org.opencontainers.image.base.name="docker.io/library/scratch"

COPY --from=builder /app /app
USER 1000
EXPOSE 8080
ENTRYPOINT ["/app"]
