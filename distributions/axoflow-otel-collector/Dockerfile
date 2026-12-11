FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc as certs
RUN apk --no-cache --update add 'ca-certificates>=20261020-r0'

FROM scratch

ARG USER_UID=10001
ARG USER_GID=10001
USER ${USER_UID}:${USER_GID}

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --chmod=755 axoflow-otel-collector /axoflow-otel-collector
# The journald receiver runs journalctl. This one reads the journal files itself, see /journalctl in the repository.
COPY --chmod=755 journalctl /usr/bin/journalctl
COPY linux_config.yaml /etc/axoflow-otel-collector/config.yaml
COPY etw_library_license.txt gofalcon_library_license.txt m365receiver_library_license.txt /etc/axoflow-otel-collector/
ENTRYPOINT ["/axoflow-otel-collector"]
CMD ["--config", "/etc/axoflow-otel-collector/config.yaml"]
EXPOSE 4317 4318 55679
