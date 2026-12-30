# Telemetry: OTLP from the services into one otel-lgtm pod

The three services export traces, metrics and logs over OTLP with the OpenTelemetry
Go SDK, configured by the standard `OTEL_*` environment variables. Everything lands in
a single `grafana/otel-lgtm` pod, which bundles the OpenTelemetry Collector,
Prometheus, Tempo, Loki and Grafana. Knative's own components export to the same
endpoint through their `config-observability` ConfigMaps.

## Considered Options

- **Separate charts for the Collector, kube-prometheus-stack, Tempo and Loki.** This
  is the shape a production cluster has. Rejected for 1.0, because it is four platform
  installs and far more memory on minikube, next to Kafka and Knative.
- **Metrics only, scraped by Prometheus.** Rejected, because it drops traces, and the
  trace across services is the clearest picture of the event flow.

## Consequences

- Grafana Labs ships `otel-lgtm` for development and demos. Its storage is inside the
  pod, so telemetry is lost when the pod restarts.
- Services push telemetry, so a pod that scales to zero flushes on shutdown and
  nothing needs to scrape it.
- With no `OTEL_EXPORTER_OTLP_ENDPOINT` set, a service runs without telemetry.
