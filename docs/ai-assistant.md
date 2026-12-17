# DevBoard AI Assistant

A chat assistant inside DevBoard that answers questions about your projects and
tasks ("what's overdue?", "what should I work on next?"). It runs on a
**self-hosted LLM via [Ollama](https://ollama.com)**, so there's no paid API,
no API keys, and task data never leaves your infrastructure.

```
browser ── POST /api/chat ──▶ nginx (no buffering) ──▶ Go backend ──▶ Ollama /api/chat
   ▲                                                     │  │
   └──────────── NDJSON token stream ◀──────────────────┘  └─▶ Postgres (task context)
```

## How it works

1. The UI sends `{message, project_id, history}`. `project_id` comes from the
   current route; `0` means "all projects" (dashboard).
2. The backend loads a compact text view of the data: one project's tasks
   (up to 100), or per-project status and overdue counts.
3. It builds the prompt: a system prompt with today's date and the data inside
   `<data>` tags, then the last 10 user/assistant turns, then the new message.
4. It calls Ollama with `stream: true` and relays each token to the browser as
   NDJSON: `{"delta":"…"}` lines, then `{"done":true}` or `{"error":"…"}`.

## Safety and limits

| Concern | Control |
|---|---|
| Prompt injection via task titles | The assistant is **read-only** (no tools), so an injected instruction can only produce a wrong answer, never a change. Data is fenced in `<data>` and labeled as untrusted. |
| Client forging a system prompt | History only accepts `user`/`assistant` roles. Anything else is dropped. |
| Overloading a CPU model | `CHAT_MAX_CONCURRENCY` slots (default 2). Requests beyond that get **429** immediately instead of queueing until they time out. |
| Runaway generations | `CHAT_TIMEOUT` (default 120s) per request. The client's Stop button cancels the upstream call. |
| Oversized input | 64 KB body limit, 2000-character messages, 10 history turns. |
| Ollama exposure | Ollama has no auth. It is never published to the host or the internet; only the backend can reach it. |

## Configuration (backend env)

| Var | Default | |
|---|---|---|
| `OLLAMA_URL` | `http://ollama:11434` | Ollama server |
| `OLLAMA_MODEL` | `qwen2.5:1.5b` | Any model from the Ollama library |
| `CHAT_MAX_CONCURRENCY` | `2` | Keep equal to Ollama's `OLLAMA_NUM_PARALLEL` |
| `CHAT_TIMEOUT` | `120s` | Go duration |

Model sizing on CPU (RAM is what matters):

| Model | Download | RAM | Notes |
|---|---|---|---|
| `qwen2.5:0.5b` | ~400 MB | ~1 GB | Fastest, weakest reasoning |
| `qwen2.5:1.5b` | ~1 GB | ~2 GB | **Default.** Good balance |
| `llama3.2:3b` | ~2 GB | ~4 GB | Best answers, slower on CPU |

## API

- `POST /chat`: body `{"message": "...", "project_id": 1, "history": [{"role":"user","content":"..."}]}` → `application/x-ndjson` stream.
  Errors before streaming starts: `400` invalid input, `429` busy, `503` Ollama unreachable, `502` model not pulled.
- `GET /chat/status`: `{"available": true, "model": "qwen2.5:1.5b", "model_ready": true}`. The UI polls this for the status dot.

## Run locally

```bash
make up    # first run pulls the model once (~1 GB) via the ollama-pull job
```

The app works while the model downloads; the assistant shows as offline (red
dot) until it's ready (green dot).

## Roadmap (AIOps)

- Phase 5 ✅: Ollama on EKS via its Helm chart (one shared instance, 10 GiB gp3 PVC for models). See [gitops-apps.md](gitops-apps.md).
- Phase 6 ✅ ([observability.md](observability.md)): Prometheus metrics (`devboard_chat_requests_total{outcome}`,
  `devboard_chat_duration_seconds`, `devboard_chat_tokens_total`, `devboard_chat_inflight`), JSON logs in Loki,
  a Grafana dashboard and alerts.
- Phase 7 ✅ ([aiops.md](aiops.md)): Alertmanager webhooks send alerts to the assistant, which explains them in plain English (shown in Grafana).
