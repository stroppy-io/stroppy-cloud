# MinIO community server built from its release tag: MinIO no longer
# publishes community images (Docker Hub denies the repository, quay has no
# tags since October 2025), so the S3 comparison runs this build from our
# registry. `make minio-image` builds and pushes it.
FROM docker.stroppy.io/library/golang:1.24 AS build
ARG RELEASE
RUN git clone --depth 1 --branch "${RELEASE}" https://github.com/minio/minio /src
WORKDIR /src
# The release tag is the version, as MinIO's own release build stamps it:
# gen-ldflags takes the tag's time (RFC 3339) and reads the commit from git.
RUN version="$(echo "${RELEASE#RELEASE.}" | sed -E 's/T([0-9]{2})-([0-9]{2})-([0-9]{2})Z/T\1:\2:\3Z/')" \
    && CGO_ENABLED=0 go build -tags kqueue -trimpath \
       -ldflags "$(MINIO_RELEASE=RELEASE go run buildscripts/gen-ldflags.go "${version}")" -o /minio .

FROM docker.stroppy.io/library/debian:12-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /minio /usr/bin/minio
ENTRYPOINT ["/usr/bin/minio"]
