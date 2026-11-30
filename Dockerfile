# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /gin-books-api .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && addgroup -S app && adduser -S app -G app
WORKDIR /app

COPY --from=builder /gin-books-api /app/gin-books-api
COPY templates ./templates
COPY static ./static

RUN mkdir -p /app/uploads/pdfs && chown -R app:app /app
USER app

ENV PORT=8080 GIN_MODE=release UPLOAD_DIR=/app/uploads/pdfs
EXPOSE 8080
VOLUME ["/app/uploads/pdfs"]

ENTRYPOINT ["/app/gin-books-api"]
