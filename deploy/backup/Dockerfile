FROM postgres:17-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends awscli ca-certificates \
    && rm -rf /var/lib/apt/lists/*
COPY deploy/backup/postgres-backup.sh /usr/local/bin/eye-postgres-backup
RUN chmod 0755 /usr/local/bin/eye-postgres-backup
USER postgres
ENTRYPOINT ["/usr/local/bin/eye-postgres-backup"]
CMD []
