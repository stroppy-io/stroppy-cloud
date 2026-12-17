# A proxy's timeouts are inactivity timers: a long query or a load is
# silent on its connection for as long as it runs, and an analytic query at a
# large scale runs for hours. A proxy must never cut one, so the timers are
# the longest HAProxy takes (2^31 - 1 ms is just over 24 days).
IDLE_TIMEOUT_S = 24 * 24 * 3600

# A TCP listener using the standard HAProxy readiness and metrics endpoints.
def tcp_config(bind_port, sql_port, peers, check_path = None, check_port = None, timeout = IDLE_TIMEOUT_S):
    health_port = check_port if check_port != None else sql_port
    # An HTTP/1.0 request without Host is refused by some servers (MinIO
    # answers 400), so the check speaks HTTP/1.1 with a Host header.
    transport = "option tcp-check" if check_path == None else "option httpchk\n    http-check send meth GET uri " + check_path + " ver HTTP/1.1 hdr Host localhost\n    http-check expect status 200"
    servers = "".join([
        "    server %s %s:%d check port %d weight 100\n" % (p.machine.name, p.ip, sql_port, health_port)
        for p in peers
    ])
    return ("""global
    maxconn 20000
    log /dev/log local0 info
    stats socket /tmp/haproxy.sock mode 660 level admin
defaults
    mode tcp
    retries 2
    timeout connect 4s
    timeout client %ds
    timeout server %ds
    timeout check 5s
    log global
    option tcplog

listen sql
    bind *:%d
    mode tcp
    balance leastconn
    %s
    default-server inter 3s fall 3 rise 2 on-marked-down shutdown-sessions
""" % (timeout, timeout, bind_port, transport)) + servers + """
listen stats
    bind *:8404
    mode http
    stats enable
    stats uri /stats
    stats refresh 5s

listen stroppy_metrics
    bind 127.0.0.1:8405
    mode http
    http-request use-service prometheus-exporter if { path /metrics }
"""
