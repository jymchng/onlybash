FROM alpine:3.20
RUN apk add --no-cache openssh-server openssh-client-default git bash curl iproute2 && adduser -D -s /bin/bash dev && sed -i 's/^dev:!/dev:*/' /etc/shadow && install -d -o dev -m 700 /home/dev/.ssh && git config --system user.name dev && git config --system user.email dev@example.com
CMD ["/bin/sh","-c","ssh-keygen -A >/dev/null; exec /usr/sbin/sshd -D -e -o PasswordAuthentication=no -o AllowTcpForwarding=yes"]
