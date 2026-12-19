FROM golang:1.24-alpine AS builder
RUN apk add --no-cache git ca-certificates

FROM alpine:3.21
RUN apk add --no-cache ca-certificates openssh-client curl jq \
    && mkdir -p /etc/valtis /root/.ssh \
    && chmod 700 /root/.ssh

# Install sing-box binary during image build on EU exit node only
ARG SING_BOX_VERSION=1.14.9
RUN curl -fsSL "https://github.com/SagerNet/sing-box/releases/download/v${SING_BOX_VERSION}/sing-box-${SING_BOX_VERSION}-linux-amd64.tar.gz" \
    | tar -xz -C /tmp \
    && mv "/tmp/sing-box-${SING_BOX_VERSION}-linux-amd64/sing-box" /usr/local/bin/sing-box \
    && chmod +x /usr/local/bin/sing-box \
    && rm -rf /tmp/sing-box-*

COPY sing-box.json /etc/valtis/sing-box.json

EXPOSE 8443/tcp 8443/udp 8444/tcp

CMD ["/usr/local/bin/sing-box", "run", "-c", "/etc/valtis/sing-box.json"]
