# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26 AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/archiver ./cmd/archiver

FROM alpine:3.20
WORKDIR /work
COPY --from=builder /out/archiver /usr/local/bin/archiver
ENTRYPOINT ["archiver"]
