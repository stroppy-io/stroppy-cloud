# The calibration container (design §10.2): sysbench, fio and iperf3 behind
# one entrypoint that prints one JSON object per line. Built for the
# machines' architecture and pushed to our registry: `make calib-image`.
FROM docker.stroppy.io/library/ubuntu:24.04

RUN apt-get update \
    && apt-get install -y --no-install-recommends sysbench fio iperf3 jq \
    && rm -rf /var/lib/apt/lists/*

COPY calib.sh /usr/local/bin/calib
RUN chmod 755 /usr/local/bin/calib

CMD ["/usr/local/bin/calib"]
