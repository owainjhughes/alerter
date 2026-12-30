# Alerter

The alerter watches targets, decides whether each observation is healthy, raises an
alert when a target fails, and posts that alert to a webhook. The domain splits into
four areas: Monitoring, Checking, Alerting and Notification.

## Language

### Monitoring

**Monitor**:
A user-defined intent to watch one target on a schedule. It carries the per-probe
success criteria: the timeout and, for http, the expected status code.
_Avoid_: Check (as a noun), Watch, Healthcheck

**Target**:
The external thing a Monitor observes. It is an http(s) URL, a host:port, or a hostname.
_Avoid_: Endpoint, host, site

**Interval**:
How often a Monitor is probed. It is a whole number of minutes, because the tick
arrives once a minute.

**Tick**:
The once-a-minute signal that makes the api emit a check for every Monitor that is due.
On the cluster a Knative PingSource sends it. On docker-compose a curl loop sends it.

### Checking

**Probe**:
A single act of contacting a Target once. It is the unit of instantaneous health.
_Avoid_: Check (as a noun), ping, hit

**CheckResult**:
The outcome of one Probe, classified against the Monitor's success criteria as `up`
or `down`. It carries the latency, the status code and any error.
_Avoid_: Sample, reading, measurement

### Alerting

**Rule**:
The policy that decides when a run of CheckResults becomes an Alert. The rule is
"N consecutive down results", and in 1.0 N is 1 for every Monitor. A Rule never
contacts the Target. It only reasons over CheckResults the checker produced.
_Avoid_: Condition, trigger, threshold

**Alert**:
A single episode of a Monitor's Target being unhealthy. It is raised when the Rule
matches and resolved by the next `up` result. A Monitor has at most one active Alert,
and a later failure is a new Alert. "OK" is the absence of an active Alert.
_Avoid_: Incident, event, notification

### Notification

**Webhook**:
The URL that receives `alert.raised` and `alert.resolved` as CloudEvents.

## Layering note

Two levels of "unhealthy" are kept separate.

- Per-probe health is decided by the checker from the Monitor's criteria. It produces
  a CheckResult and is instantaneous.
- Alerting policy is decided by the evaluator from a sequence of CheckResults. It
  produces Alerts and depends on history.

The checker is stateless. All state across probes lives in the evaluator, in memory.

## Example dialogue

> **Dev**: When a Probe times out, is that an Alert?
> **Domain expert**: No. A timed-out Probe is one CheckResult with status `down`.
> Whether that becomes an Alert depends on the Rule.
> **Dev**: So the checker decides up or down, and the Rule does not?
> **Domain expert**: Right. The checker classifies each Probe against the Monitor's
> criteria. The Rule only looks at the stream of CheckResults.
