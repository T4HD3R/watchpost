---
title: Watchpost operations manual
description: Install, verify and operate a self-hosted artifact delivery gateway.
aside: false
---
# Watchpost

Collect files from a directory, a schedule or CI. Keep one retained copy, deliver it through configured channels, and trace the result back to its source.

## Start locally

With the binary on your PATH:

```sh
watchpost serve --addr 127.0.0.1:8080
```

Open **http://127.0.0.1:8080** to create an administrator. From a second terminal, run `watchpost status --json`. For a server installation use [the production runbook](./operations/deployment).

| I need to… | Start here |
| --- | --- |
| Get my first file through | [Quickstart](./guide/quickstart) · [Delivery channels](./channels/overview) |
| Push a CI artifact or send a customer a link | [Streaming ingest](./api/streaming-ingest) · [Recipient links](./guide/signed-downloads) |
| Understand what survives a restart | [Architecture](./guide/architecture) · [Backup and recovery](./operations/recovery) |
| Diagnose a stalled delivery | [Troubleshooting](./operations/troubleshooting) · [Metrics](./operations/observability) |
| Automate against a stable interface | [HTTP API](./api/reference) · [CLI](./api/cli) · [Agent operations](./operations/agent) |

## Hand off to an agent

> Read the Watchpost operations skill shipped with this binary's source revision. Validate configuration, start on loopback, check readiness, and report the result without secrets. Preview changes and require explicit scope before issuing links or changing credentials.

The [agent guide](./operations/agent) distinguishes local configuration, live status, and commands that write state.
