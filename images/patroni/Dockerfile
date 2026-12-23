ARG BASE=postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57
FROM ${BASE}
ARG PATRONI_VERSION=4.1.5
RUN apt-get update && apt-get install -y --no-install-recommends python3-venv curl \
    && python3 -m venv /opt/patroni \
    && /opt/patroni/bin/pip install --no-cache-dir "patroni[etcd3]==${PATRONI_VERSION}" "psycopg2-binary==2.9.13" \
    && rm -rf /var/lib/apt/lists/*
ENV PATH="/opt/patroni/bin:${PATH}"
COPY entrypoint.sh /usr/local/bin/patroni-entrypoint
RUN chmod 755 /usr/local/bin/patroni-entrypoint
ENTRYPOINT ["patroni-entrypoint"]
CMD ["/etc/stroppy/patroni.yml"]
