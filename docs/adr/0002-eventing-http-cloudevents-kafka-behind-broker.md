# Eventing: HTTP and CloudEvents in the app, Kafka behind the Knative Broker

Services never import a Kafka client. They are HTTP servers that receive and emit
CloudEvents, and each one POSTs its output to a configured sink URL. On docker-compose
the sink is the next service. On the cluster the sink is a Knative Kafka Broker, and
Triggers route each event type to its subscriber, with Kafka as the durable transport
underneath. The Go code is the same in both places. Only the wiring differs.

Scheduling uses a Knative PingSource that POSTs a tick to the api once a minute. The
api decides which Monitors are due from the clock alone. A Monitor is due on the
minutes its interval divides. The api stores no scheduling state, so it can scale to
zero between ticks.

## Considered Options

- **Services talk to Kafka directly.** Rejected, because under Knative the Broker owns
  the Kafka client, and the compose wiring would need different code from the cluster.
- **Always-on scheduler Deployment with a ticker.** Rejected in favour of PingSource,
  which is the Knative-native source and needs no pod of its own.
- **A `last_checked_at` column per Monitor.** Rejected, because it costs a write per
  Monitor per tick and the clock already answers the question.

## Consequences

- PingSource is cron-based, so one minute is the finest interval. Monitor intervals
  are whole minutes.
- Monitors with the same interval are all probed in the same minute.
- docker-compose has no PingSource, so a curl loop container sends the tick there.
