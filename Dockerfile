# Go cross-compiles, so the build stage always runs natively (no emulation).
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -ldflags "-s -w -X main.version=$VERSION" -o /iann ./cmd/iann

FROM alpine:3.20
RUN apk add --no-cache ca-certificates iputils \
 && adduser -D -h /var/lib/iann iann
COPY --from=build /iann /usr/local/bin/iann
USER iann
WORKDIR /etc/iann
ENV IANN_CONFIG=/etc/iann/iann.yaml IANN_DATA_DIR=/var/lib/iann
VOLUME ["/etc/iann", "/var/lib/iann"]
EXPOSE 8080
ENTRYPOINT ["iann"]
CMD ["serve"]
