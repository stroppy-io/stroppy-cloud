# What the S3 storages of std have alike: the key a stand opens them with and
# the job that creates a bucket.
load("@stand", "job")

PORT = 9000

# The stand is disposable and private to its run: the key opens only its own
# buckets. Its form (GK and 24 hex digits, a 64-hex secret) is the one Garage
# takes; the others take any.
_key, _secret, _region = "GK5374726f707079537461ff01", "5374726f707079207374616e64206f6e6c792c206e6f74206120736563726574", "us-east-1"
access = struct(key = _key, secret = _secret, region = _region,
                env = {"AWS_ACCESS_KEY_ID": _key, "AWS_SECRET_ACCESS_KEY": _secret, "AWS_REGION": _region})

def bucket_jobs(names, on, after):
    """One job per bucket, through one node, once `after` is done."""
    return [job("bucket_" + name, on = on, after = [after], image = "curlimages/curl:8.23.0", security_opt = ["no-new-privileges"],
                cmd = ["-fsS", "--max-time", "30", "--retry", "60", "--retry-delay", "2", "--retry-all-errors", "--aws-sigv4", "aws:amz:%s:s3" % _region,
                       "--user", _key + ":" + _secret, "-X", "PUT", "http://127.0.0.1:%d/%s" % (PORT, name)]) for name in names]

def table_bucket_jobs(names, on, after):
    """The same for buckets that keep Iceberg tables: the S3 Tables API."""
    return [job("table_bucket_" + name, on = on, after = [after], image = "curlimages/curl:8.23.0", security_opt = ["no-new-privileges"],
                cmd = ["-fsS", "--max-time", "30", "--retry", "60", "--retry-delay", "2", "--retry-all-errors", "--aws-sigv4", "aws:amz:%s:s3tables" % _region,
                       "--user", _key + ":" + _secret, "-H", "Content-Type: application/json", "-X", "PUT", "--data", json.encode({"name": name}),
                       "http://127.0.0.1:%d/buckets" % PORT]) for name in names]

def hadoop_xml(values):
    """A configuration of the Hadoop family, name -> value."""
    return "\n".join(['<?xml version="1.0" encoding="UTF-8"?>', "<configuration>"] +
                     ["  <property><name>%s</name><value>%s</value></property>" % kv for kv in values.items()] + ["</configuration>", ""])

def s3a_site(port):
    """How Hadoop's S3 client reaches the storage at a port of its own machine."""
    out = {}
    for scheme in ["s3a", "s3"]:
        out.update({
            "fs.%s.impl" % scheme: "org.apache.hadoop.fs.s3a.S3AFileSystem", "fs.AbstractFileSystem.%s.impl" % scheme: "org.apache.hadoop.fs.s3a.S3A",
            "fs.%s.endpoint" % scheme: "http://127.0.0.1:%d" % port, "fs.%s.path.style.access" % scheme: "true",
            "fs.%s.connection.ssl.enabled" % scheme: "false", "fs.%s.access.key" % scheme: _key, "fs.%s.secret.key" % scheme: _secret,
            "fs.%s.aws.credentials.provider" % scheme: "org.apache.hadoop.fs.s3a.SimpleAWSCredentialsProvider",
            "fs.%s.connection.maximum" % scheme: "1500",
        })
    return out

def in_order(service, on):
    """The addresses of a service's instances in one order on every machine."""
    return [p.ip for p in sorted(service.on(on).instances(), key = lambda p: p.machine.name)]
