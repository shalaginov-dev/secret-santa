FROM golang:1.26-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o server ./cmd/bot

FROM alpine:3.21
RUN apk --no-cache add ca-certificates
WORKDIR /app

COPY --from=builder /app/server .
COPY --from=builder /app/migrations ./migrations

CMD ["./server"]