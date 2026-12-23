# MaxScale has no Prometheus endpoint, and the exporters that exist read a
# fifth of what its REST API gives. This one reads all of it: every number is
# a metric named by its path, every state a series with the value 1.
SCRIPT = r"""
import base64, http.server, json, os, re, sys, urllib.request

API = os.environ["MAXSCALE_URL"]
AUTH = "Basic " + base64.b64encode(os.environ["MAXSCALE_LOGIN"].encode()).decode()
# kind of the object -> its collection; one object answers without a list
KINDS = {"server": "servers", "service": "services", "monitor": "monitors", "listener": "listeners",
         "thread": "maxscale/threads", "maxscale": "maxscale", "query_classifier": "maxscale/query_classifier"}
# What names an element of a list; settings do not change in a run.
NAMES = ("name", "id", "connection_name", "time", "server", "operation")
SKIP = {"parameters", "commit", "log", "classification", "module"}

def fetch(path):
    request = urllib.request.Request(API + "/v1/" + path, headers={"Authorization": AUTH})
    with urllib.request.urlopen(request, timeout=5) as answer:
        data = json.load(answer)["data"]
    return data if isinstance(data, list) else [data]

def walk(name, value, labels, out):
    if isinstance(value, bool) or isinstance(value, (int, float)):
        out.setdefault(name, []).append((labels, float(value)))
    elif isinstance(value, str):
        if name.endswith(("_state", "_status")) and len(value) < 100:
            for state in value.split(", "):
                out.setdefault(name, []).append((dict(labels, value=state), 1.0))
    elif isinstance(value, dict):
        for key, inner in value.items():
            if key not in SKIP:
                walk(name + "_" + re.sub(r"[^a-z0-9]+", "_", key.lower()).strip("_"), inner, labels, out)
    elif isinstance(value, list):
        for inner in value:
            if isinstance(inner, dict):
                key = next((k for k in NAMES if isinstance(inner.get(k), (str, int, float))), None)
                if key is not None:
                    rest = {k: v for k, v in inner.items() if k != key}
                    label = key if key not in labels else "of_" + key
                    walk(name, rest, dict(labels, **{label: str(inner[key])}), out)

def page():
    out = {}
    for kind, path in KINDS.items():
        try:
            for one in fetch(path):
                labels = {} if kind in ("maxscale", "query_classifier") else {kind: str(one["id"])}
                attributes = one["attributes"]
                # The numbers of a thread sit one level deeper than the others'.
                if set(attributes) == {"stats"}:
                    attributes = attributes["stats"]
                walk("maxscale" if kind == "maxscale" else "maxscale_" + kind, attributes, labels, out)
            up = 1.0
        except Exception as error:
            print(json.dumps({"level": "error", "msg": "read failed", "path": path, "error": str(error)}), file=sys.stderr, flush=True)
            up = 0.0
        out.setdefault("maxscale_exporter_read", []).append(({"path": path}, up))
    lines = []
    for name in sorted(out):
        lines.append("# TYPE %s untyped" % name)
        seen = set()
        for labels, value in out[name]:
            text = ",".join('%s=%s' % (k, json.dumps(labels[k], ensure_ascii=False)) for k in sorted(labels))
            if text not in seen:
                seen.add(text)
                lines.append("%s{%s} %r" % (name, text, value))
    return ("\n".join(lines) + "\n").encode()

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = page()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; version=0.0.4")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass

if __name__ == "__main__":
    http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
"""
