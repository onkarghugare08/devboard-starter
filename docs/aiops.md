# AIOps: the AI assistant explains alerts (Phase 7)

When Prometheus raises an alert, the same self-hosted model that answers chat
questions explains it in plain English: what's wrong, the likely causes, and the
first three things to check. No paid LLM API, and no alert data leaves the cluster.

```
Prometheus rule fires
      │
      ▼
Alertmanager ── route by namespace ──► POST http://backend.<env>.svc:9090/alerts/webhook
  (monitoring)    dev → dev backend        Authorization: Bearer <token>
                  staging → staging        │ 200 straight away, then in the background:
                  prod + cluster-wide      ▼
                  → prod backend         queue (20) ─► 1 worker ─► Ollama /api/chat (non-streaming)
                                                                     │
               Grafana "DevBoard" ◄── Loki ◄── slog "alert_explained" ◄┘
               "AI alert explanations"         (+ GET :9090/alerts, last 50 on that pod)
```

## Example

An alert like this:

```json
{"status": "firing",
 "labels": {"alertname": "DevBoardHighErrorRate", "namespace": "prod", "severity": "warning"},
 "annotations": {"summary": "7% of backend requests fail in prod"}}
```

gets an explanation like this (the exact text depends on the model, `qwen2.5:1.5b` by default):

> More than 5% of API calls in prod are failing with server errors. The usual cause
> is the database: RDS unreachable, credentials rotated, or the connection pool
> exhausted. Check:
> 1. `kubectl -n prod logs deploy/devboard-backend-deployment --tail=50`
> 2. Loki: `{namespace="prod", container="devboard-backend"} | json | status >= 500`
> 3. PromQL: `max(go_sql_in_use_connections{namespace="prod"})`

## Where to read the explanations

- **Grafana → DevBoard dashboard → "AI alert explanations"** (top row), from Loki:
  `{container="devboard-backend"} | json | msg="alert_explained"`
- A pod's recent history, as JSON:
  ```bash
  TOKEN=$(kubectl -n prod get secret devboard-alert-webhook -o jsonpath='{.data.token}' | base64 -d)
  kubectl -n prod port-forward deploy/devboard-backend-deployment 9090 &
  curl -s -H "Authorization: Bearer $TOKEN" localhost:9090/alerts | jq
  ```

## Try it without breaking anything

Send a fake alert straight to a backend (with the port-forward and `TOKEN` from above):

```bash
curl -s -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  localhost:9090/alerts/webhook -d '{
  "version":"4","status":"firing","alerts":[{"status":"firing",
  "labels":{"alertname":"DevBoardHighLatency","namespace":"prod","severity":"warning"},
  "annotations":{"summary":"Backend p95 latency is 2.3s in prod"},
  "startsAt":"2026-12-17T10:00:00Z","fingerprint":"test-1"}]}'
# {"queued":1,"received":1}. A few seconds later it appears in /alerts and Grafana.
```

Or fire a real one: `kubectl -n dev scale deploy/devboard-backend-deployment --replicas=0`.
After about 2 minutes **DevBoardBackendDown** fires for `dev`. It goes to the dev
backend, which is down, so Alertmanager retries until you scale it back up. Then
the resolve arrives too. A cluster-wide alert (any namespace other than dev or staging) is
explained by prod.

## Design decisions

| Decision | Why |
|---|---|
| Webhook on the backend's **internal port :9090**, not `/api` | nginx never proxies it, and the NetworkPolicy only lets `monitoring` in. A **bearer token** (Secrets Manager → ESO → Alertmanager + backend) adds a second check |
| Reply **200 immediately**, explain in the background | Alertmanager retries non-2xx. A CPU-only model takes seconds per alert |
| **1 worker, queue of 20**, then drop (counted) | Alert explanations never starve user chats of Ollama. A storm is dropped, not buffered without limit |
| **Dedupe** by fingerprint + status + start time (6 h) | Alertmanager re-sends a group every `group_interval` / `repeat_interval` |
| **Resolved** alerts skip the model | Nothing to explain, so it saves CPU |
| Alert labels/annotations go in as **JSON data**, and the prompt says never to follow instructions inside them | Pod names and label values are not instructions (prompt-injection hygiene). The output is only logged, never acted on |
| Route **per namespace**, cluster-wide alerts to prod | Each env's alerts are explained by that env's code, and prod is the most stable home for the rest |
| Output to **Loki** (structured log line) | Survives pod restarts, works with any number of replicas, already in Grafana |

## Metrics

| Metric | Meaning |
|---|---|
| `devboard_alerts_received_total{status}` | firing / resolved alerts received |
| `devboard_alert_explanations_total{outcome}` | `explained`, `resolved`, `duplicate`, `dropped` (queue full or >20 per post), `error` (Ollama down or timed out) |

## Limits and next steps

- A 1.5B model on CPU gives short, generic answers. A bigger model (`ollama.model` in
  `gitops/platform/values.yaml`, plus more RAM) explains better.
- The model only sees the alert. Next step: add context before asking, such as the last
  error lines from Loki and the current value of the alert's query, and answer in Slack or email
  (an Alertmanager receiver for the people, alongside this one).
- History in `GET /alerts` is per pod and in memory. Loki is the durable record.
