FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e as certs
RUN apk --no-cache --update add 'ca-certificates>=20261020-r0'

FROM scratch

ARG USER_UID=10001
ARG USER_GID=10001
USER ${USER_UID}:${USER_GID}

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --chmod=755 axoflow-otel-collector /axoflow-otel-collector
COPY linux_config.yaml /etc/axoflow-otel-collector/config.yaml
COPY etw_library_license.txt gofalcon_library_license.txt m365receiver_library_license.txt /etc/axoflow-otel-collector/
ENTRYPOINT ["/axoflow-otel-collector"]
CMD ["--config", "/etc/axoflow-otel-collector/config.yaml"]
EXPOSE 4317 4318 55679
