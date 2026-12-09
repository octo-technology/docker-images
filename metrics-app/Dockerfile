# Metrics app: Prometheus metrics and structured access logs for training.
#
# VERSION and BUILD_TIMESTAMP are declared before the first FROM (global
# scope) so both stages can use them: the repository CI passes them as
# build-args (see .github/workflows/generic-docker-build.yml). An ARG
# declared before a FROM must be re-declared inside a stage to be visible
# there, hence the bare "ARG" lines below.
ARG VERSION=dev
ARG BUILD_TIMESTAMP=unknown

FROM docker.io/library/golang:1.27-alpine AS builder

ARG VERSION
ARG BUILD_TIMESTAMP

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION} -X main.buildDate=${BUILD_TIMESTAMP}" \
    -o /app .

FROM scratch
ARG VERSION
ARG BUILD_TIMESTAMP

LABEL org.opencontainers.image.title="Metrics App"
LABEL org.opencontainers.image.authors="Joseph Page <josephpage@users.noreply.github.com>, Yannig Perré <yannig.perre@octo.com>"
LABEL org.opencontainers.image.description="Demo application exposing Prometheus metrics and structured access logs for OCTO training sessions"
LABEL org.opencontainers.image.url="https://www.octo.academy"
LABEL org.opencontainers.image.vendor="OCTO Technology"
LABEL org.opencontainers.image.source="https://github.com/octo-technology/docker-images/tree/main/metrics-app"
LABEL org.opencontainers.image.licenses="MIT"
LABEL org.opencontainers.image.version="${VERSION}"
LABEL org.opencontainers.image.created="${BUILD_TIMESTAMP}"
LABEL org.opencontainers.image.base.name="docker.io/library/scratch"

COPY --from=builder /app /app
USER 1000
EXPOSE 8080
ENTRYPOINT ["/app"]
