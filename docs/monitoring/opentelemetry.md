---
stage: Verify
group: Runner Core
description: OpenTelemetry tracing configuration.
title: OpenTelemetry tracing
---

{{< details >}}

- Tier: Free, Premium, Ultimate
- Offering: GitLab.com, GitLab Self-Managed, GitLab Dedicated

{{< /details >}}

GitLab Runner supports exporting distributed traces using [OpenTelemetry](https://opentelemetry.io/) (OTel).
This provides visibility into job execution, build stages, API calls, and executor operations.

OTel tracing operates alongside the existing [Prometheus metrics](../_index.md) and does not replace them.

## Configuration

Configure OpenTelemetry tracing in `config.toml` with the `[opentelemetry]` section:

```toml
[opentelemetry]
  endpoint = "grpc://otel-collector:4317"
  traces_sampler = "always_on"
```

### Configuration options

| Setting | Description | Default |
|---------|-------------|---------|
| `endpoint` | OTLP endpoint for all signals. Supports `http://`, `https://`, `grpc://`, `grpcs://` schemes. | (empty, disabled) |
| `traces_endpoint` | Override endpoint for traces only. | Uses `endpoint` |
| `metrics_endpoint` | Override endpoint for metrics only. | Uses `endpoint` |
| `logs_endpoint` | Override endpoint for logs only. | Uses `endpoint` |
| `traces_sampler` | Sampling strategy: `always_on`, `always_off`, `traceidratio`, `parentbased_traceidratio`, `parentbased_always_on`, `parentbased_always_off`. | `always_on` |
| `traces_sampler_arg` | Argument for ratio-based samplers (0.0 to 1.0). | `1.0` |
| `metrics_interval` | How often to export metrics. | `30s` |
| `traces_enabled` | Enable or disable trace export. | `true` (when endpoint is set) |
| `metrics_enabled` | Enable or disable metrics export. | `true` (when endpoint is set) |
| `logs_enabled` | Enable or disable log export. | `false` |

### Resource attributes

Add custom [resource attributes](https://opentelemetry.io/docs/concepts/resources/) to all telemetry:

```toml
[opentelemetry]
  endpoint = "grpc://otel-collector:4317"

  [opentelemetry.resource_attributes]
    "deployment.environment" = "production"
    "service.namespace" = "ci"
```

The default resource attributes are:

- `service.name` = `gitlab-runner`
- `service.version` = (runner version)

## Environment variable configuration

As an alternative to `config.toml`, configure OTel using standard
[OpenTelemetry environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/):

| Environment variable | Description |
|---------------------|-------------|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP endpoint for all signals |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | OTLP endpoint for traces (overrides general endpoint) |
| `OTEL_TRACES_SAMPLER` | Sampler name |
| `OTEL_TRACES_SAMPLER_ARG` | Sampler argument |
| `OTEL_RESOURCE_ATTRIBUTES` | Comma-separated `key=value` pairs |
| `OTEL_SERVICE_NAME` | Override the service name |

Configuration in `config.toml` takes priority over environment variables.

## Exported spans

When OTel is enabled, the runner exports the following spans:

### Job execution

A root span `job_execution` is created for each job, with attributes:

- `ci.job.id`
- `ci.project.id`
- `ci.pipeline.id`
- `ci.pipeline.source`
- `ci.runner.id`
- `ci.runner.executor`
- `ci.job.status` (set when the job completes)

### Build stages

Child spans are created for each build stage:

- `build.prepare_script`
- `build.get_sources`
- `build.restore_cache`
- `build.download_artifacts`
- `build.build_script`
- `build.after_script`
- `build.archive_cache`
- `build.upload_artifacts_on_success`
- `build.cleanup_file_variables`

### API calls

Spans for GitLab API interactions:

- `gitlab_api.request_job`
- `gitlab_api.update_job`
- `gitlab_api.patch_trace`

Each includes `http.method`, `gitlab.api.endpoint`, and `http.status_code` attributes.

### Executor operations

Docker executor:

- `docker.pull_helper_image`
- `docker.pull_build_image`

Kubernetes executor:

- `k8s.setup_build_pod`
- `k8s.wait_pod_running`

## Trace context propagation

The runner injects [W3C Trace Context](https://www.w3.org/TR/trace-context/) into the job environment
as the `TRACEPARENT` and `TRACESTATE` variables. This allows instrumented applications
in your CI jobs to attach their spans to the runner's trace, enabling end-to-end
distributed tracing from the runner through your test or deployment scripts.

Example usage in `.gitlab-ci.yml`:

```yaml
test:
  script:
    - echo "Trace context: $TRACEPARENT"
    # Instrumented test frameworks can use TRACEPARENT automatically
    - ./run-tests --otel-propagate
```

## Example: Jaeger

To collect traces locally with [Jaeger](https://www.jaegertracing.io/):

1. Start Jaeger:

   ```shell
   docker run -d --name jaeger \
     -p 4317:4317 \
     -p 16686:16686 \
     jaegertracing/all-in-one:latest
   ```

1. Configure the runner:

   ```toml
   [opentelemetry]
     endpoint = "grpc://localhost:4317"
   ```

1. Open the Jaeger UI at `http://localhost:16686` and select the `gitlab-runner` service.

## Example: OpenTelemetry Collector

To forward traces to any backend through the [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/):

1. Configure the collector with an OTLP receiver and your desired exporter.
1. Point the runner at the collector:

   ```toml
   [opentelemetry]
     endpoint = "grpc://otel-collector:4317"
     traces_sampler = "parentbased_traceidratio"
     traces_sampler_arg = "0.1"
   ```
