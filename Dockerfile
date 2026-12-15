FROM docker.m.daocloud.io/library/alpine:3.22
WORKDIR /app

COPY artifacts/release/bin/general-quarters /usr/local/bin/general-quarters
COPY artifacts/release/bin/gqbot /usr/local/bin/gqbot
COPY artifacts/release/bin/gqcli /usr/local/bin/gqcli
COPY content /app/content
COPY artifacts/release/web/dist /app/web/dist
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod 0755 /usr/local/bin/docker-entrypoint.sh && chmod -R a+rX /app/content /app/web/dist

ENV GQ_DATA_DIR=/data GQ_DB_PATH=/data/generalquarters.db PORT=8080
USER 1000:1000
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 CMD wget -qO- "http://127.0.0.1:${PORT:-8080}/healthz" || exit 1
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["-config", "/etc/gq/config.json"]
