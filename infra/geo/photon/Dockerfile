# Photon 1.x runs its own embedded OpenSearch instance. The JRE image is
# Debian-based so the embedded OpenSearch native libraries work; the Alpine JRE
# image is not a safe base for it.
FROM eclipse-temurin:21-jre-jammy

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl zstd \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /photon

COPY entrypoint.sh /usr/local/bin/photon-entrypoint.sh
RUN chmod +x /usr/local/bin/photon-entrypoint.sh

EXPOSE 2322

ENTRYPOINT ["/usr/local/bin/photon-entrypoint.sh"]
