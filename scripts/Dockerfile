# syntax=docker/dockerfile:1

FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PYTHONPATH=/app

WORKDIR /app

RUN groupadd --gid 10001 appgroup \
    && useradd --uid 10001 --gid appgroup --create-home --shell /usr/sbin/nologin appuser \
    && mkdir -p /data \
    && chown -R 10001:10001 /app /data

COPY aviasales/ ./aviasales/
COPY converter/ ./converter/
COPY fetch_aviasales.py convert_to_csv.py run_collector.py ./

USER 10001:10001

VOLUME ["/data"]

HEALTHCHECK --interval=60s --timeout=5s --start-period=20s --retries=3 \
    CMD python -c "import os, time; hb = os.getenv('HEARTBEAT_FILE', '/tmp/collector_heartbeat'); age = time.time() - float(open(hb).read()); assert age >= 0" || exit 1

ENTRYPOINT ["python", "/app/run_collector.py"]
