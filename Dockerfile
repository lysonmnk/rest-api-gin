# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
ARG GIT_COMMIT=unknown
ARG BUILD_TIME=unknown
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X 'main.version=${VERSION}' -X 'main.gitCommit=${GIT_COMMIT}' -X 'main.buildTime=${BUILD_TIME}'" \
    -o /gin-books-api .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && addgroup -S app && adduser -S app -G app
WORKDIR /app

COPY --from=builder /gin-books-api /app/gin-books-api
COPY templates ./templates
COPY static ./static

RUN mkdir -p /app/uploads/pdfs && chown -R app:app /app
USER app

ARG VERSION=dev
ARG GIT_COMMIT=unknown
ARG BUILD_TIME=unknown
LABEL org.opencontainers.image.title="gin-books-api" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${GIT_COMMIT}" \
      org.opencontainers.image.created="${BUILD_TIME}"

ENV PORT=8080 GIN_MODE=release UPLOAD_DIR=/app/uploads/pdfs
EXPOSE 8080
VOLUME ["/app/uploads/pdfs"]

ENTRYPOINT ["/app/gin-books-api"]
