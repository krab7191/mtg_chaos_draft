# Go compiles for the target itself, so an ARM image builds at full speed on x86.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine AS builder
ARG VERSION
ARG TARGETOS TARGETARCH

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags="-X main.Version=${VERSION}" -o server .

FROM alpine:3.25

RUN apk --no-cache add ca-certificates && \
    addgroup -S app && adduser -S app -G app

WORKDIR /app
COPY --from=builder /app/server .

USER app

EXPOSE 8080

CMD ["./server"]
