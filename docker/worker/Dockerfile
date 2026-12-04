# Local test worker: only needs SSH, the coordinator uploads the agent itself.
# Do not use this image outside a trusted test network.
FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends openssh-server ca-certificates passwd \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /run/sshd /data/videos \
    && echo 'root:workerpass' | chpasswd \
    && ssh-keygen -A \
    && printf '%s\n' \
        'PermitRootLogin yes' \
        'PasswordAuthentication yes' \
        'KbdInteractiveAuthentication no' \
        'UsePAM no' \
        > /etc/ssh/sshd_config.d/99-worker.conf

EXPOSE 22

CMD ["/usr/sbin/sshd", "-D", "-e"]
