FROM postgres:17-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends awscli age ca-certificates python3 \
    && rm -rf /var/lib/apt/lists/*
COPY deploy/backup/postgres-backup.sh /usr/local/bin/eye-postgres-backup
COPY deploy/backup/restore-drill.sh /usr/local/bin/eye-restore-drill
COPY deploy/backup/snapshot-reconcile.py /usr/local/bin/snapshot-reconcile.py
COPY deploy/backup/restore_target.py /usr/local/bin/restore_target.py
RUN chmod 0755 /usr/local/bin/eye-postgres-backup /usr/local/bin/eye-restore-drill
USER postgres
ENTRYPOINT ["/usr/local/bin/eye-postgres-backup"]
CMD []
