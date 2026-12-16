# Axoflow Distribution for OpenTelemetry Collector

This repository assembles Axoflow Distribution for OpenTelemetry Collector.

The distribution contains:

- Binaries for linux_amd64, linux_arm64, windows_amd64 and windows_arm64
- Multi-arch container images (at least amd64 and arm64)

## The journald receiver in the container image

The container image has a `journalctl` of its own for the journald receiver. It reads the journal
files of the host, which you mount into the container. See [journalctl](journalctl/README.md).

## Learn more

- [Overview and quickstart blog post](https://axoflow.com/reinvent-kubernetes-logging-with-telemetry-controller/)

## Install

All of our releases can be found on this repo's [releases page](https://github.com/axoflow/axoflow-otel-collector-releases/releases).

### Linux

More information can be found [here](distributions/axoflow-otel-collector/README_linux.md)

### Windows

More information can be found [here](distributions/axoflow-otel-collector/README_windows.md)
