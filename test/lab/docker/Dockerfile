# One image per distribution for the IANN test lab: sshd, sudo, an "iann"
# user with passwordless sudo, and labsvc for the stand-in services.
#   docker build --build-arg BASE=rockylinux/rockylinux:9 test/lab/docker
ARG BASE=ubuntu:24.04

# labsvc cross-compiles, so this stage always runs natively.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine3.25 AS labsvc
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY labsvc/main.go .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /labsvc main.go

FROM ${BASE}
LABEL org.iann.lab=host
COPY setup.sh /opt/lab/
RUN sh /opt/lab/setup.sh
COPY --from=labsvc /labsvc /opt/lab/labsvc
COPY entrypoint.sh /opt/lab/
EXPOSE 22
STOPSIGNAL SIGTERM
ENTRYPOINT ["/bin/sh", "/opt/lab/entrypoint.sh"]
