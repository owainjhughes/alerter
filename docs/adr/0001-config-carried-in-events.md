# Config carried in events

Only the api reads or writes Postgres. Cross-service data travels in event payloads
("fat events"). When the api handles a tick it stamps each due Monitor's success
criteria and Rule threshold into `check.requested`. The checker copies that snapshot
into `check.completed`, so the evaluator has the Rule in the event and needs no
database of its own. The checker and evaluator are pure event processors with no
synchronous dependency on the api, which is what lets the checker scale to zero.

## Considered Options

- **Shared or queried config store.** The evaluator reads the api's `monitors` table
  or calls the api synchronously. Rejected, because it couples the services into a
  distributed monolith and breaks independent scaling.

## Consequences

- Event payloads are larger and carry the config as of scheduling time. An edit to a
  Monitor takes effect on its next probe.
- The evaluator holds Alert state in memory, so it runs as exactly one always-on
  replica and forgets active Alerts when it restarts.
