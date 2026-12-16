# The Hive metastore of Impala's quickstart with the S3A jars it does not
# ship, taken from Impala's own image so the versions match: hadoop-aws and
# the parts of the AWS SDK v2 bundle that S3A needs (a whole bundle on the
# metastore's classpath clashes with its own libraries). `make impala-hms-image`
# builds and pushes it.
ARG IMPALA=4.5.3
FROM apache/impala:${IMPALA}-impalad_coord_exec AS impala
USER root
RUN mkdir /jars && cp /opt/impala/lib/hadoop-aws-*.jar /jars/hadoop-aws.jar && cp /opt/impala/lib/bundle-2.23.5.jar /jars/bundle.jar

FROM python:3.13-alpine AS slim
COPY --from=impala /jars /jars
RUN python3 -I - <<'PY'
import zipfile

allowed = {"s3", "sts", "sso", "ssooidc", "s3control", "kms"}
with zipfile.ZipFile("/jars/bundle.jar") as source, zipfile.ZipFile("/jars/aws-sdk-v2.jar", "w", zipfile.ZIP_DEFLATED) as target:
    for name in source.namelist():
        if name.startswith("software/amazon/awssdk/services/"):
            if name.split("/")[4] not in allowed:
                continue
        elif not name.startswith(("software/amazon/", "org/reactivestreams")):
            continue
        target.writestr(name, source.read(name))
PY

ARG IMPALA
FROM apache/impala:${IMPALA}-impala_quickstart_hms
COPY --from=slim /jars/hadoop-aws.jar /jars/aws-sdk-v2.jar /opt/hive/lib/
