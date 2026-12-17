# DevBoard: from a Docker app to GitOps on AWS with AIOps

DevBoard is a small task tracker: a React UI, a Go API, Postgres, and a
self-hosted AI assistant. This repo takes it all the way from `docker compose up`
to a production-style platform:

- **DevSecOps CI/CD**: 8 gated stages
- **AWS EKS** built with Terraform
- **GitOps** with Argo CD
- **dev / staging / prod** environments, with RDS in prod
- **Observability**: Prometheus, Grafana and Loki
- **AIOps**: the AI model explains production alerts in plain English

Everything is free or open source except the AWS bill, and no paid LLM API is used.

```
browser ─► frontend (React, nginx) ─/api─► backend (Go) ─► Postgres
                                              └─/chat──► Ollama (self-hosted LLM)
```

- **frontend**: the React app, served by nginx, which forwards `/api/*` to the backend.
- **backend**: a Go API for projects and tasks, plus the AI assistant (`/chat`).
  It also has an internal port (:9090) for Prometheus metrics and the alert webhook.
- **database**: Postgres, loaded with example projects and tasks on first start.
- **Ollama**: runs the chat model (`qwen2.5:1.5b` by default) on CPU. Your data never leaves the machine or cluster.

**Where to start:**

| I want to… | Go to |
|---|---|
| Run it on my laptop | [Part 2: Docker Compose](#part-2--the-easy-way-docker-compose) (or Part 1 to learn it by hand) |
| See the whole journey and how a change reaches prod | [The whole workflow](#the-whole-workflow-end-to-end) |
| Run it on Kubernetes locally | [docs/kubernetes.md](docs/kubernetes.md) and [kind/README.md](kind/README.md) |
| Put it on AWS | [Run it on AWS](#run-it-on-aws-eks) |

---

## What you need

- **Docker** (with Docker Compose, which comes with Docker Desktop).
- That's it for running it locally. You do **not** need Node, Go, Postgres or an
  AI API key: they all run inside containers.
- For the AWS part only: Terraform ≥ 1.14, the AWS CLI v2, `kubectl` and `helm`
  (see [docs/infra.md](docs/infra.md)).

---

## Part 1 — The manual way (do it by hand to understand it)

Run all commands from this folder. We'll start the three pieces one by one, the
hard way, so you can see exactly what Docker Compose does for you later.

### Step 1: Create a network

Containers can only find each other by name if they're on the **same network**.
So first we make one:

```bash
docker network create devboard-net
```

### Step 2: Build the images

The frontend and backend are *our* code, so we build an image for each. The
database is not our code — it's the official Postgres image — so there's
nothing to build for it.

```bash
docker build -t devboard-frontend ./frontend
docker build -t devboard-backend ./backend
```

The first build downloads base images and compiles the code, so it can take a
few minutes. Later builds are much faster.

### Step 3: Run the database

We name it `postgres`. The backend will look for it by that exact name. The
`-v ./init/postgres:...` line loads the example data the first time it starts.

```bash
docker run -d --name postgres --network devboard-net \
  -e POSTGRES_USER=devboard \
  -e POSTGRES_PASSWORD=devboard \
  -e POSTGRES_DB=devboard \
  -v "$PWD/init/postgres":/docker-entrypoint-initdb.d:ro \
  -p 5432:5432 \
  postgres:16-alpine
```

### Step 4: Run the backend

We name it `backend` (the frontend looks for this name). We also tell it how to
reach the database with `POSTGRES_URL` — notice it uses the name `postgres`.

```bash
docker run -d --name backend --network devboard-net \
  -e PORT=8080 \
  -e POSTGRES_URL="postgres://devboard:devboard@postgres:5432/devboard?sslmode=disable" \
  -p 8081:8080 \
  devboard-backend
```

### Step 5: Run the frontend

It serves the app on port 4173 inside the container; we map it to 8080 on your
machine.

```bash
docker run -d --name frontend --network devboard-net \
  -p 8080:4173 \
  devboard-frontend
```

### Step 6: Open it and check

Open **http://localhost:8080** in your browser — you should see the DevBoard
dashboard with some example tasks. (If the page shows an error for a second on
first load, the backend is still starting up — just refresh.)

Then check the wiring from the terminal:

```bash
curl http://localhost:8081/health                      # backend says OK
curl "http://localhost:8080/api/tasks?project_id=1"    # app → backend → database
```

### Step 7: Stop and clean up

```bash
docker rm -f frontend backend postgres
docker network rm devboard-net
```

### The one thing to remember: names

The backend finds the database using the name `postgres` (see `POSTGRES_URL`).
The frontend finds the backend using the name `backend` (see
`frontend/vite.config.js`). So those container **names must match**, and they
only work because everything is on the same `devboard-net` network.

That's a lot of typing, and you have to start them in the right order. This is
exactly the problem Docker Compose solves.

---

## Part 2 — The easy way: Docker Compose

Compose does everything from Part 1 — the network, the names, the order, the
environment values — from one file (`docker-compose.yml`).

First, create your settings file (one time only). Compose reads it to fill in
passwords and ports, so the stack won't start without it:

```bash
cp .env.example .env
```

Then start everything with one command:

```bash
docker compose up --build
```

The first build can take a few minutes. When it's done, open
**http://localhost:8080** in your browser.

Stop it:

```bash
docker compose down
```

| Piece    | Open in browser / curl        | Notes                                   |
| -------- | ----------------------------- | --------------------------------------- |
| Frontend | http://localhost:8080         | the app; forwards `/api` to the backend |
| Backend  | http://localhost:8081/health  | the Go API (the app uses it via `/api`) |
| Postgres | localhost:5432                | user / password from `.env` (`POSTGRES_USER` / `POSTGRES_PASSWORD`) |

---

## Part 3 — The shortcut: `make`

You don't even have to remember the Compose commands. Run `make` to see what's
available:

```bash
make           # list all commands
make setup     # create your .env file (first time only)
make up        # build and start everything
make down      # stop everything
make logs      # watch the logs
make reset     # wipe the database and start fresh
make smoke     # quick check that everything works
```

`make up` creates `.env` for you automatically, so it's the simplest way to start.

> `make` is optional. It's already available on Linux and macOS (on macOS you may
> need Xcode Command Line Tools: `xcode-select --install`). On Windows, either use
> WSL or just run the `docker compose` commands from Part 2 directly.

---

## Settings live in `.env`

All the changeable values (passwords, ports) live in one file. The first time,
copy the example:

```bash
cp .env.example .env     # or: make setup
```

`.env.example` is the template kept in git. Your real `.env` is ignored by git,
so in a real project your secrets never get committed.

---

## The API (for reference)

The browser calls these as `/api/...`; the backend serves them at the root (port 8080).

| Method | Path                      | What it does                          |
| ------ | ------------------------- | ------------------------------------- |
| GET    | `/projects`               | list projects                         |
| POST   | `/projects`               | create a project                      |
| GET    | `/tasks?project_id=N`     | list tasks in a project               |
| POST   | `/tasks`                  | create a task                         |
| PATCH  | `/tasks/:id`              | update a task (e.g. change status)    |
| GET    | `/search?q=&project_id=N` | search tasks by title                 |
| GET    | `/health`                 | health check                          |
| POST   | `/chat`                   | ask the AI assistant (streams NDJSON) |
| GET    | `/chat/status`            | is the AI model online and pulled?    |

**Internal port :9090** (never proxied by nginx; on EKS, only the `monitoring`
namespace may reach it):

| Method | Path              | What it does |
| ------ | ----------------- | ------------ |
| GET    | `/metrics`        | Prometheus metrics ([docs/observability.md](docs/observability.md)) |
| POST   | `/alerts/webhook` | Alertmanager sends alerts here; the AI explains them ([docs/aiops.md](docs/aiops.md)) |
| GET    | `/alerts`         | the last 50 alert explanations held by this pod |

The AI assistant (**Ask DevBoard** button, bottom right) runs on a self-hosted
Ollama model: no API keys, and your data stays local. See
[docs/ai-assistant.md](docs/ai-assistant.md).

---

## The whole workflow, end to end

### How the project was built, phase by phase

Each phase is one commit on `main`, built on the previous one:

| Phase | What was added | Why | Details |
|---|---|---|---|
| 1. Security | Trivy, gosec and npm audit scans. Distroless / nginx-unprivileged images, deps bumped, committed secrets removed | Images went from 5 CRITICAL + 85 HIGH CVEs to **0 CRITICAL / 0 HIGH** before anything is deployed | [phase1 report](docs/security/phase1-vulnerability-report.md) |
| 2. AI assistant | `/chat` streaming from a self-hosted **Ollama** model that knows the project's tasks | An AI feature with no paid API and no data leaving the system | [ai-assistant.md](docs/ai-assistant.md) |
| 3. CI/CD | 8 ordered DevSecOps stages, image tags pinned in git, manual promote to staging/prod | Every change is scanned and tested; git history *is* the deploy log | [cicd.md](docs/cicd.md) |
| 4. Infrastructure | Terraform: VPC, **EKS 1.36** on `m7i-flex.large`, ECR, GitHub OIDC, RDS, Pod Identity, Argo CD, ALB + NLB | Reproducible infra, no AWS keys anywhere, ~20 min to build and tear down | [infra.md](docs/infra.md) |
| 5. GitOps apps | Helm chart per env, External Secrets, RDS with TLS, schema Job, hardening, NetworkPolicies, HPA, shared Ollama | Argo CD deploys dev / staging / prod from git; nothing secret in git | [gitops-apps.md](docs/gitops-apps.md) |
| 6. Observability | App metrics + JSON logs, kube-prometheus-stack, Loki, Alloy, DevBoard dashboard and alerts | Golden signals per environment, logs in one place | [observability.md](docs/observability.md) |
| 7. AIOps | Alertmanager → backend webhook → the AI model explains each alert | On-call gets "what's wrong and what to check" instead of a bare alert name | [aiops.md](docs/aiops.md) |

### How a change travels from your laptop to prod

```
 1. code ──► git push / pull request
                │
 2. GitHub Actions: devsecops-pipeline.yml (every PR and every push to main)
    ┌───────────────────────────────────────────────────────────────────────────┐
    │ 01 secrets scan (gitleaks)  02 dependency scan (govulncheck, npm audit)   │
    │ 03 code scan + tests (go vet/test, golangci-lint, gosec, eslint, vitest)  │
    │ 04 Dockerfile lint (hadolint)  05 build images  06 Trivy image scan       │
    │ ── a pull request stops here: every gate must pass to merge ──            │
    │ 07 push  devboard-{backend,frontend}:<git-sha>  to Docker Hub,            │
    │          and to Amazon ECR when ECR_ENABLED=true                          │
    │ 08 deploy-dev: write that image into deploy/envs/dev/values.yaml, commit  │
    │          (the ECR image when ECR_REGISTRY is set, else Docker Hub)        │
    └───────────────────────────────────────────────────────────────────────────┘
                │ (a git commit, not a kubectl command)
 3. Argo CD (in the cluster) notices the commit within ~3 min
    └─ Application devboard-dev renders devboard-chart with
       values.yaml + values-eks.yaml + deploy/envs/dev/values.yaml  ──► namespace dev
       (External Secrets pulls the DB password from AWS Secrets Manager)
                │
 4. You test on  http://<NLB>:8082  (dev)
                │
 5. Promote: Actions → promote.yml → target=staging
    re-scans dev's images, copies the same image refs to deploy/envs/staging ──► Argo CD ──► http://<NLB>:8081
                │
 6. Promote: target=prod (needs approval on the 'prod' GitHub Environment)
    ──► Argo CD ──► namespace prod on RDS, autoscaled  ──► http://<NLB>/
                │
 7. Running in prod
    backend :9090/metrics ──► Prometheus ──► Grafana dashboard  (http://<ALB>/grafana/)
    every pod's logs ──────► Alloy ──► Loki ──► Grafana
                │
 8. Something breaks ─► alert rule fires ─► Alertmanager ─► backend /alerts/webhook
    ─► Ollama explains it ─► "AI alert explanations" panel in Grafana
                │
 9. Roll back = revert the commit in deploy/envs/<env>/values.yaml (Argo CD syncs it)
```

The same artifact moves through every environment: the image built and
scanned once in CI is the one that reaches prod. On EKS, the nodes pull it from
**Amazon ECR** in the same region. Kind pulls the Docker Hub copy. Nothing is `kubectl apply`-ed by
hand, and the cluster always matches git (Argo CD self-heals manual edits).

### What runs where on AWS

```
                               Internet
            ┌──────────────────────┴──────────────────────────┐
   ALB devboard-admin (your IP only)               NLB devboard-app (public)
     /         → Argo CD                             :80 prod  :8081 staging  :8082 dev
     /grafana  → Grafana                                     │
                                                    Envoy Gateway (Gateway API)
 ┌──────────────────────── EKS 1.36 (m7i-flex.large, 2 AZs) ─┴──────────────────────┐
 │ argocd        Argo CD + the root "platform" app (everything below comes from git)│
 │ kube-system   LB Controller, Cluster Autoscaler, EBS CSI, metrics-server         │
 │ external-secrets   ESO ◄── AWS Secrets Manager (Pod Identity, no keys)           │
 │ dev, staging  frontend · backend · Postgres (EBS gp3)                            │
 │ prod          frontend · backend (HPA 2-4) ─────────────► RDS Postgres 16 (TLS)  │
 │ ollama        one shared LLM for all envs (10 GiB model volume)                  │
 │ monitoring    Prometheus · Alertmanager · Grafana · Loki · Alloy                 │
 └──────────────────────────────────────────────────────────────────────────────────┘
   nodes pull app images from Amazon ECR (devboard-backend / devboard-frontend)
   region us-west-2 · 2-3 × m7i-flex.large on-demand · CI reaches AWS via GitHub OIDC
```

---

## CI/CD

`devsecops-pipeline.yml` calls `01-secrets-scan.yml` … `08-deploy-dev.yml` in
order. Every PR runs the blocking gates: tests, lint, govulncheck, npm audit,
gitleaks, hadolint and a Trivy image scan. gosec reports to GitHub code scanning without blocking. Merges to `main` push SHA-tagged images and
bump `deploy/envs/dev`. Staging and prod are promoted by hand with
`promote.yml`, with an approval step for prod. See [docs/cicd.md](docs/cicd.md).

GitHub setup: secrets `DOCKERHUB_USERNAME` / `DOCKERHUB_TOKEN`. Images go to Docker Hub,
and that's what Kind pulls. On EKS, set the variables `ECR_ENABLED=true`, `AWS_REGION`,
`AWS_ROLE_ARN` and `ECR_REGISTRY` (Terraform outputs). CI then pushes to Amazon ECR too
and deploys from ECR. Go is pinned with `toolchain go1.27.5` in `backend/go.mod`, so CI
tests and scans the same Go the image is built with. See [docs/cicd.md](docs/cicd.md#enabling-ecr-after-phase-4).

## Run it on AWS (EKS)

> 💰 **Region us-west-2, nodes `m7i-flex.large` (free-tier eligible).** EKS itself has no
> free tier, so on the AWS Free Plan everything is paid from your credits: about
> **$0.43/hour (~$10/day)** while it runs (EKS control plane, NAT, 2 nodes, RDS, two
> load balancers, small volumes). Run `terraform destroy` after every session.
> Full table: [docs/infra.md](docs/infra.md#-cost--read-before-apply).

```bash
# 1. Terraform state bucket (once per account)
cd infra/bootstrap && terraform init && terraform apply
terraform output -raw backend_hcl > ../eks/backend.hcl

# 2. The cluster + Argo CD (~20 min). Set api_allowed_cidrs to your IP/32 first.
cd ../eks && cp terraform.tfvars.example terraform.tfvars
terraform init -backend-config=backend.hcl
terraform apply
$(terraform output -raw kubeconfig_command)

# 3. Watch Argo CD build everything else from git (~10 min)
kubectl -n argocd get applications          # all Synced / Healthy

# 3b. Push and deploy images from ECR instead of Docker Hub (once per apply)
gh variable set ECR_ENABLED  --body true
gh variable set AWS_REGION   --body us-west-2
gh variable set AWS_ROLE_ARN --body "$(terraform output -raw github_actions_role_arn)"
gh variable set ECR_REGISTRY --body "$(terraform output -raw ecr_registry)"
gh workflow run devsecops-pipeline.yml --ref main   # images -> ECR, dev -> ECR refs

# 4. Open it
kubectl -n envoy-gateway-system get gateway devboard -o jsonpath='{.status.addresses[0].value}'   # app NLB
terraform output argocd_access              # Argo CD
terraform output grafana_access             # Grafana

# 5. End of the day: delete the apps (their EBS volumes) and load balancers first
kubectl -n argocd delete application devboard-dev devboard-staging devboard-prod ollama kube-prometheus-stack loki
terraform destroy
# ECR repos are destroyed too: next session, re-run step 3b after apply
# (or `gh variable delete ECR_REGISTRY` to deploy from Docker Hub again)
```

Step by step, with checks: [docs/infra.md](docs/infra.md) (runbook) →
[docs/gitops-apps.md](docs/gitops-apps.md) → [docs/observability.md](docs/observability.md) →
[docs/aiops.md](docs/aiops.md).

## Folder layout

```
.
├── docker-compose.yml      local stack: frontend + backend + postgres + ollama
├── Makefile                make up / down / logs / reset / smoke
├── .env.example            local settings template (copy to .env)
├── frontend/               React (Vite) app + nginx config (proxies /api)
├── backend/                Go API: main.go, chat.go (AI), metrics.go, alerts.go (AIOps)
├── init/postgres/          schema + seed data (safe to re-run)
├── .github/workflows/      devsecops-pipeline.yml (stages 01-08) + promote.yml
├── scripts/                gitops-set-image.sh / gitops-commit.sh (used by CI)
├── devboard-chart/         Helm chart: values.yaml (Kind) + values-eks.yaml (EKS)
├── deploy/envs/            dev / staging / prod values: the image tags Argo CD deploys
├── gitops/platform/        Argo CD app-of-apps: controllers, Ollama, monitoring, the 3 envs
├── infra/                  Terraform: bootstrap (state bucket) + eks (everything AWS)
├── k8s/, kind/             plain manifests + Kind config, to learn Kubernetes by hand
├── k8s/eks/, README_EKS.md the earlier eksctl + raw-manifest EKS setup (legacy, reference)
└── docs/                   one doc per phase (see the table above)
```

## Documentation index

| Doc | Topic |
|---|---|
| [docs/kubernetes.md](docs/kubernetes.md), [helm.md](helm.md), [kind/README.md](kind/README.md) | Kubernetes and Helm on a local Kind cluster |
| [docs/security/phase1-vulnerability-report.md](docs/security/phase1-vulnerability-report.md) | Phase 1: scans, findings, fixes |
| [docs/ai-assistant.md](docs/ai-assistant.md) | Phase 2: the AI assistant |
| [docs/cicd.md](docs/cicd.md) | Phase 3: pipeline and promotion |
| [docs/infra.md](docs/infra.md) | Phase 4: Terraform, cost, runbook |
| [docs/gitops-apps.md](docs/gitops-apps.md) | Phase 5: Helm per env, secrets, RDS, hardening |
| [docs/observability.md](docs/observability.md) | Phase 6: metrics, logs, dashboard, alerts |
| [docs/aiops.md](docs/aiops.md) | Phase 7: AI alert explanations |
| [README_EKS.md](README_EKS.md) | the earlier manual EKS setup (legacy) |
