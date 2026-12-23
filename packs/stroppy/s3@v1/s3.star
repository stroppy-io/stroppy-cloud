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

def in_order(service, on):
    """The addresses of a service's instances in one order on every machine."""
    return [p.ip for p in sorted(service.on(on).instances(), key = lambda p: p.machine.name)]
