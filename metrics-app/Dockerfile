FROM docker.io/library/golang:1.27-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG APP_VERSION=1.0.0
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${APP_VERSION}" -o /app .

FROM scratch
COPY --from=builder /app /app
USER 1000
EXPOSE 8080
ENTRYPOINT ["/app"]
