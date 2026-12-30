# alerter

alerter is a small uptime monitor. You register a URL, a `host:port` or a hostname, it probes each one on a schedule, and it posts an alert to a webhook when a target goes down and again when it recovers.

It exists to learn the cloud-native stack properly rather than to ship a product. The monitoring logic is kept simple on purpose, so the interesting part is the platform underneath. Three Go services run on [Knative](https://knative.dev) Serving. They talk in [CloudEvents](https://cloudevents.io) routed by a Knative Eventing broker, with [Kafka](https://kafka.apache.org) (run by [Strimzi](https://strimzi.io)) as the transport. A [Helm](https://helm.sh) chart describes the app and [ArgoCD](https://argo-cd.readthedocs.io) deploys it from git. Traces, metrics and logs leave every service over [OpenTelemetry](https://opentelemetry.io) and land in [Grafana](https://grafana.com).

![Architecture: PingSource ticks the api, the broker routes events to the checker and evaluator, alerts go to a webhook](docs/alerter-architecture.svg)

## How it works

1. A Knative PingSource sends a tick to the api once a minute.
2. The api reads the monitors from Postgres and publishes one `check.requested` event for each monitor that is due.
3. The broker delivers that event to the checker.
4. The checker probes the target once.
5. The checker publishes `check.completed` with the result, `up` or `down`.
6. The broker delivers that event to the evaluator.
7. The evaluator publishes `alert.raised` on a failure and `alert.resolved` on the next success, and a broker Trigger POSTs those to your webhook.

No service imports a Kafka client. Each one is an HTTP server that receives a CloudEvent and POSTs its output to a sink URL. On the cluster the sink is the broker. On docker-compose the sink is the next service, so the same binaries run in both places.

| Service | Job | Scaling on the cluster |
|---|---|---|
| `api` | REST API for monitors, and the scheduler that handles the tick | 0 to 5 pods |
| `checker` | Probes one target per event, holds no state | 0 to 3 pods |
| `evaluator` | Decides when a run of results is an alert | exactly 1 pod, because alert state is in memory |

| Event type | From | To |
|---|---|---|
| `io.alerter.check.requested` | api | checker |
| `io.alerter.check.completed` | checker | evaluator |
| `io.alerter.alert.raised` | evaluator | webhook |
| `io.alerter.alert.resolved` | evaluator | webhook |

The reasoning behind these choices is in [docs/adr](docs/adr), and the domain vocabulary is in [docs/CONTEXT.md](docs/CONTEXT.md).

## 🚀 The quick way

This runs the three services, Postgres and Grafana with [Docker Compose](https://docs.docker.com/compose/). It needs Docker and make. There is no Kafka and no Knative here. A small curl container stands in for the PingSource.

*Run in the root of this repo:*

```bash
make up
```

*Create one monitor that works and one that cannot:*

```bash
curl -X POST localhost:8080/v1/monitors -H 'Content-Type: application/json' \
  -d '{"name":"example","type":"http","target":"https://example.com","intervalSeconds":60,"timeoutSeconds":5,"enabled":true}'

curl -X POST localhost:8080/v1/monitors -H 'Content-Type: application/json' \
  -d '{"name":"broken","type":"tcp","target":"localhost:9","intervalSeconds":60,"timeoutSeconds":5,"enabled":true}'
```

The tick fires at the top of the next minute. Then `make logs` shows the whole flow. These are real lines from one tick, with the container name prefix removed:

```text
time=2026-12-30T12:38:00.228Z level=INFO msg=tick monitors=2 emitted=2
time=2026-12-30T12:38:00.221Z level=INFO msg=probed monitor=example target=https://example.com status=up latencyMs=70
time=2026-12-30T12:38:00.227Z level=INFO msg=probed monitor=broken target=localhost:9 status=down latencyMs=0
time=2026-12-30T12:38:00.225Z level=INFO msg=evaluated monitor=example status=up
time=2026-12-30T12:38:00.227Z level=WARN msg="alert raised" monitor=broken target=localhost:9 reason="1 consecutive failures"
```

Grafana is at <http://localhost:3000> (user `admin`, password `admin`), with a dashboard named **Alerter**. `make down` stops everything.

> [!NOTE]
> Each service logs one `Post "http://lgtm:4318/v1/logs": ... connection refused` line when the stack starts. Grafana's container takes a few seconds longer to start than the Go services, and only those first log lines miss it.

> [!TIP]
> To see the alert leave the system, give compose a webhook URL: `ALERT_WEBHOOK_URL=https://your-receiver.example make up`. The evaluator POSTs each alert there as a CloudEvent.

| Port | What |
|---|---|
| 8080 | api |
| 3000 | Grafana |

## ☸️ The interesting way

This runs the real thing on [minikube](https://minikube.sigs.k8s.io). You need Docker, minikube and kubectl.

*Start a cluster. These are the sizes this was last run with:*

```bash
minikube start --cpus=6 --memory=10g
```

> [!IMPORTANT]
> Check the machine has that memory and about 10 GB of disk to spare first. On a 32 GB Windows machine that was also running other containers, the system disk filled during the install and Docker Desktop shut down. Deleting the cluster gave back about 9 GB.

*Install the platform, from the root of this repo:*

```bash
make platform
```

`deploy/platform/install.sh` installs everything in this table. A first run pulls a lot of images, so give it time. It is safe to run again.

| Component | Version | Namespace |
|---|---|---|
| Knative Serving and Kourier | 1.22.1 | `knative-serving`, `kourier-system` |
| Knative Eventing | 1.22.2 | `knative-eventing` |
| Knative Kafka Broker | 1.22.1 | `knative-eventing` |
| Strimzi operator and a one-node Kafka cluster | 1.4.0 | `kafka` |
| Kafka UI | 0.7.2 | `kafka` |
| `grafana/otel-lgtm` | 0.44.0 | `observability` |
| ArgoCD | 3.6.7 | `argocd` |

The last thing the script does is apply `argocd/application.yaml`. From then on ArgoCD deploys `charts/alerter` from the `main` branch of this repository into the `alerter` namespace, and keeps the cluster matching git. Nothing runs `kubectl apply` or `helm install` for the app.

*Watch it arrive:*

```bash
kubectl -n argocd get application alerter
kubectl -n alerter get ksvc,trigger,pingsource
```

That second command printed this on a cluster with a webhook configured. It is real output:

```text
NAME                                      URL                                            LATESTCREATED       LATESTREADY         READY   REASON
service.serving.knative.dev/alerter-api   http://alerter-api.alerter.svc.cluster.local   alerter-api-00001   alerter-api-00001   True
service.serving.knative.dev/checker       http://checker.alerter.svc.cluster.local       checker-00001       checker-00001       True
service.serving.knative.dev/evaluator     http://evaluator.alerter.svc.cluster.local     evaluator-00001     evaluator-00001     True

NAME                                                        BROKER    SUBSCRIBER_URI                                   AGE   READY   REASON
trigger.eventing.knative.dev/checker-on-tick                alerter   http://checker.alerter.svc.cluster.local         62s   True
trigger.eventing.knative.dev/evaluator-on-check-completed   alerter   http://evaluator.alerter.svc.cluster.local       62s   True
trigger.eventing.knative.dev/webhook-on-alert-raised        alerter   http://event-display.alerter.svc.cluster.local   62s   True
trigger.eventing.knative.dev/webhook-on-alert-resolved      alerter   http://event-display.alerter.svc.cluster.local   62s   True

NAME                                            SINK                                                         SCHEDULE    AGE   READY   REASON
pingsource.sources.knative.dev/scheduler-tick   http://alerter-api.alerter.svc.cluster.local/internal/tick   * * * * *   62s   True
```

> [!NOTE]
> The api pod restarts once or twice on a first deploy. It exits when Postgres is not accepting connections yet, and Kubernetes starts it again.

### Reaching the api

No external domain is configured, so Knative keeps the services cluster-local. Forward Knative's internal gateway and tell it which service you want with a `Host` header. Use the gateway and not a pod directly, because the gateway is the path that wakes a service that has scaled to zero.

*In one terminal:*

```bash
kubectl -n kourier-system port-forward svc/kourier-internal 8080:80
```

*In another:*

```bash
curl -H 'Host: alerter-api.alerter.svc.cluster.local' localhost:8080/v1/ping
```

Create monitors with the same curl commands as the quick way, plus that header.

### Seeing an alert arrive

The webhook URL is the `alertWebhookUrl` value in `charts/alerter/values.yaml`. Set it, commit and push, and ArgoCD adds two Triggers that POST alert events to it. A handy receiver for a demo is Knative's `event_display` image, which prints every CloudEvent it gets.

*Run a receiver inside the cluster, then set `alertWebhookUrl` to `http://event-display.alerter.svc.cluster.local`:*

```bash
kubectl -n alerter create deployment event-display \
  --image=gcr.io/knative-releases/knative.dev/eventing/cmd/event_display
kubectl -n alerter expose deployment event-display --port 80 --target-port 8080
kubectl -n alerter logs deploy/event-display -f
```

That is a real event, delivered through Kafka by the broker:

```text
☁️  cloudevents.Event
Context Attributes,
  specversion: 1.0
  type: io.alerter.alert.raised
  source: alerter-evaluator
  id: dfc3447b-78fa-452c-b8ed-46e151617e79
  time: 2026-12-30T12:22:02.785288768Z
  datacontenttype: application/json
Extensions,
  knativekafkaoffset: 4
  knativekafkapartition: 6
Data,
  {
    "monitorId": "a68cd583-afe1-4f14-b39d-42659add352e",
    "name": "broken",
    "status": "down",
    "reason": "1 consecutive failures",
    "at": "2026-12-30T12:22:02Z"
  }
```

### Things to try

- Set every monitor's `intervalSeconds` to `300` with a `PUT`. The api logs `emitted=0` on four ticks out of five. With no events arriving, Knative scales the checker to zero, and the next due tick starts a new pod. Watch it with `kubectl -n alerter get pods -w`.
- Fix the broken monitor's target with a `PUT`. The next probe produces `alert.resolved`.
- Open Kafka UI with `kubectl -n kafka port-forward svc/kafka-ui 8088:80` and read the broker's topic at <http://localhost:8088>.
- Edit `pingSchedule` or a `max-scale` annotation in the chart, push, and watch ArgoCD roll it out.

## 🔭 Telemetry

Every service sends traces, metrics and logs over OTLP to one `grafana/otel-lgtm` container, which holds the OpenTelemetry Collector, Prometheus, Tempo, Loki and Grafana. On the cluster, `install.sh` also points Knative's own components at it through their `config-observability` ConfigMaps.

*Open Grafana on the cluster:*

```bash
kubectl -n observability port-forward svc/lgtm 3000:3000
```

| Signal | What to look at |
|---|---|
| Metrics | The **Alerter** dashboard. Probes per minute, probe latency, alert transitions, HTTP request rate. |
| Traces | Explore, Tempo, search for the span `POST /internal/tick`. |
| Logs | Explore, Loki, `{service_name="alerter-evaluator"}`. Every line carries the `trace_id` of the tick that caused it. |

| Metric in Prometheus | Meaning |
|---|---|
| `alerter_probe_duration_milliseconds` | Histogram of probe latency, labelled `monitor` and `status` |
| `alerter_alerts_total` | Alerts, labelled `monitor` and `transition` (`raised` or `resolved`) |
| `http_server_request_duration_seconds` | Every inbound request, from the `otelhttp` middleware |
| `kn_*` and `kafka_*` | Knative and the Kafka broker's own metrics, on the cluster only |

One tick is one trace. On compose it is eleven spans across the three services. This is a real one:

```text
+   0.0ms  alerter-api        POST /internal/tick  SERVER      26.8ms
+   1.1ms  alerter-api        POST                 CLIENT      22.5ms
+   1.6ms  alerter-checker    POST /               SERVER      21.4ms
+   1.8ms  alerter-checker    probe                INTERNAL    19.5ms
+  21.6ms  alerter-checker    POST                 CLIENT       1.4ms
+  22.2ms  alerter-evaluator  POST /               SERVER       0.3ms
+  23.8ms  alerter-api        POST                 CLIENT       2.8ms
+  24.2ms  alerter-checker    POST /               SERVER       2.2ms
+  24.3ms  alerter-checker    probe                INTERNAL     0.9ms
+  25.4ms  alerter-checker    POST                 CLIENT       0.9ms
+  25.6ms  alerter-evaluator  POST /               SERVER       0.3ms
```

On the cluster a tick with two monitors was a 63-span trace, because Knative and the Kafka broker add their own spans and pass the trace context along. These are 13 lines of that real trace, in order. They show the PingSource adapter, Knative's activator and queue-proxy, the api, and the hop through Kafka to the checker:

```text
+    0.0ms  pingsource-mt-adapter    cloudevents.http./internal/tick              CLIENT        19.2ms
+    3.3ms  activator                handle                                       SERVER        15.2ms
+    3.8ms  alerter-api              queue                                        SERVER        14.0ms
+    4.9ms  alerter-api              POST /internal/tick                          SERVER        12.5ms
+    6.6ms  alerter-api              POST                                         CLIENT         4.8ms
+    7.2ms  kafka-broker-receiver    POST                                         SERVER         4.0ms
+    8.0ms  kafka-broker-receiver    kafka_send                                   PRODUCER       3.8ms
+   12.6ms  kafka-broker-dispatcher  kafka_receive                                CONSUMER      32.2ms
+   13.9ms  kafka-broker-dispatcher  POST                                         CLIENT        30.5ms
+   15.4ms  activator                handle                                       SERVER        26.2ms
+   16.0ms  checker                  queue                                        SERVER        24.8ms
+   16.5ms  alerter-checker          POST /                                       SERVER        23.8ms
+   18.7ms  alerter-checker          probe                                        INTERNAL      15.5ms
```

> [!NOTE]
> A service started without `OTEL_EXPORTER_OTLP_ENDPOINT` runs with no telemetry at all. That is what `make run-api` does.

## API

The full contract is served at `/openapi.yaml` and lives in `services/api/api/openapi.yaml`.

| Method and path | What it does |
|---|---|
| `POST /v1/monitors` | Create a monitor |
| `GET /v1/monitors` | List monitors |
| `GET /v1/monitors/{id}` | Get one |
| `PUT /v1/monitors/{id}` | Replace one |
| `DELETE /v1/monitors/{id}` | Delete one |
| `GET /v1/ping` | Returns `pong` |
| `GET /healthz`, `GET /readyz` | Liveness and readiness |
| `POST /internal/tick` | The scheduler tick, called by the PingSource |

| Monitor field | Rule |
|---|---|
| `type` | `http`, `tcp` or `dns` |
| `target` | An http(s) URL, a `host:port`, or a hostname, to match the type |
| `intervalSeconds` | At least 60 and a multiple of 60, because the tick arrives once a minute |
| `timeoutSeconds` | At least 1 and no more than the interval |
| `expectedStatus` | http only, defaults to 200 |

## 🧪 Development

The code is one Go module, built with Go 1.26.

| Command | What it does |
|---|---|
| `make test` | Unit tests with the race detector |
| `make lint` | [golangci-lint](https://golangci-lint.run) |
| `make run-api` | The api alone, with an in-memory store and no telemetry |
| `make up`, `make down`, `make logs` | The compose stack |
| `make platform` | Install the cluster platform |

| Environment variable | Used by | Meaning |
|---|---|---|
| `ALERTER_DB_DSN` | api | Postgres connection string. Unset means an in-memory store. |
| `ALERTER_SINK_URL` | all three | Where the service POSTs its output events |
| `ALERTER_LOG_FORMAT` | all three | `json` (default) or `text` |
| `ALERTER_LOG_LEVEL` | all three | `debug`, `info` (default), `warn` or `error` |
| `ALERTER_HTTP_ADDR` | all three | Listen address, default `:8080` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | all three | OTLP endpoint. Unset means no telemetry. |

| Path | Contents |
|---|---|
| `services/api`, `services/checker`, `services/evaluator` | The three services |
| `internal/` | Shared packages for config, events, logging, the HTTP server and telemetry |
| `charts/alerter` | The Helm chart that ArgoCD deploys |
| `argocd/application.yaml` | The ArgoCD Application |
| `deploy/platform/install.sh` | The platform install script |
| `deploy/k8s` | Manifests for Kafka, Kafka UI and the telemetry pod |
| `local/docker-compose.yaml` | The compose stack |
| `build/Dockerfile` | One Dockerfile for all three services, chosen by the `SERVICE` build arg |

## CI and releases

`.github/workflows/ci.yaml` runs on every pull request and every push to `main`. It runs `go vet`, the tests with the race detector, the Postgres integration test against a service container, golangci-lint and `helm lint`.

A release is a git tag. Pushing `v1.2.3` makes the same workflow build the three images and push them to `ghcr.io` tagged `1.2.3`. CI never deploys. ArgoCD does that when the chart's `appVersion` in `charts/alerter/Chart.yaml` names the new tag, so a release is "bump `appVersion`, merge, tag".

> [!IMPORTANT]
> Merge before the images exist and ArgoCD will show `ImagePullBackOff` until the tag build finishes. It recovers by itself.

> [!NOTE]
> If the image push fails with `permission_denied: write_package`, the package on ghcr was first pushed by hand and is not linked to this repository. Add the repository under the package's settings, in "Manage Actions access", with the Write role.

## Looking Forward

These are the known flaws, each with the fix it should get.

- The evaluator keeps alert state in memory. It forgets active alerts when it restarts and cannot run more than one replica. The fix is to store alert state in Postgres under a schema the evaluator owns.
- The alert rule is fixed at one failed probe. The threshold already travels in every event, so the fix is a per-monitor field in the API and the `monitors` table.
- The webhook receives a raw CloudEvent, which Slack and similar tools will not render. The fix is a small notifier service that subscribes to the alert events and formats them.
- The webhook URL and the Postgres password sit in `values.yaml` in git. The fix is [Sealed Secrets](https://github.com/bitnami-labs/sealed-secrets), so that only an encrypted form is committed.
- A tick can be delivered twice, and then every due monitor is probed twice. This showed up after a PingSource was deleted and recreated, and lasted until the PingSource adapter restarted. The fix is for the evaluator to ignore a second result for the same monitor and minute.
- Intervals are whole minutes and every monitor with the same interval is probed in the same minute. The fix is a scheduler with its own clock and a per-monitor offset.
- `grafana/otel-lgtm` is built for demos and keeps its data inside the pod. The fix is separate Collector, Prometheus, Tempo and Loki installs with persistent volumes.
- The api exits if Postgres is not up yet and relies on Kubernetes to restart it. The fix is to retry the first connection with a backoff.
- The services are only reachable through a port-forward. The fix is a real domain for Knative with TLS.
- The platform is installed by a shell script on a local cluster. The fix is [Terraform](https://developer.hashicorp.com/terraform) for the cluster and platform, which is also the path to running this on GKE.
- Kafka UI uses the `provectuslabs` image, which stopped releasing in 2024. The fix is the maintained `kafbat/kafka-ui` fork.
