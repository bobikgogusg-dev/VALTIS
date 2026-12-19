FROM alpine:3.21

RUN apk add --no-cache openssh-server ca-certificates \
    && adduser -D -s /usr/sbin/nologin tunnel \
    && passwd -u tunnel \
    && mkdir -p /home/tunnel/.ssh /run/sshd \
    && chmod 700 /home/tunnel/.ssh \
    && chown -R tunnel:tunnel /home/tunnel/.ssh \
    && ssh-keygen -A

COPY sshd_config /etc/ssh/sshd_config

EXPOSE 22 443

CMD ["/usr/sbin/sshd", "-D", "-e"]
