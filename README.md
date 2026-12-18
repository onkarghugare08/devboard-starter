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
| Put it on AWS, every command in order | [Run it on AWS, step by step](#run-it-on-aws-eks-step-by-step) |
| See it running | [Screenshots](#screenshots) |

---

## Screenshots

Running on AWS EKS (us-west-2), deployed by Argo CD from this repo.

**The app on prod, with the self-hosted AI assistant answering from the database**
![DevBoard on prod with the AI assistant](docs/images/app-ai-assistant.png)

**CI: the 8-stage DevSecOps pipeline, all gates green**
![DevSecOps pipeline](docs/images/pipeline.png)

**Promotion to prod, after manual approval**
![Promote to prod](docs/images/promote-prod-approval.png)

**Argo CD: every platform and app component Synced / Healthy**
![Argo CD applications](docs/images/argocd-apps.png)

**Argo CD: the prod app tree (Deployments, ReplicaSets, Pods, HPA, schema Job)**
![Argo CD prod tree](docs/images/argocd-prod-tree.png)

**kubectl: nodes, prod pods and Argo CD apps**
![kubectl output](docs/images/kubectl-terminal.png)

<details>
<summary>AWS console: EKS, ECR, RDS and the S3 state bucket</summary>

![EKS cluster](docs/images/eks-cluster.png)
![ECR repositories](docs/images/ecr-repos.png)
![RDS prod database](docs/images/rds-prod.png)
![Terraform state bucket in S3](docs/images/s3-state-bucket.png)

</details>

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

If the backend keeps logging `waiting for postgres`, an old database volume is
using a different password. See [If something goes wrong](#if-something-goes-wrong).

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
   Terraform state: S3 bucket devboard-tfstate-<account>-us-west-2 (versioned, kept after destroy)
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

## Run it on AWS (EKS), step by step

> 💰 **Region us-west-2, nodes `m7i-flex.large` (free-tier eligible).** EKS itself has no
> free tier, so on the AWS Free Plan everything is paid from your credits: about
> **$0.43/hour (~$10/day)** while it runs (EKS control plane, NAT, 2 nodes, RDS, two
> load balancers, small volumes). Run `terraform destroy` after every session.
> Full table: [docs/infra.md](docs/infra.md#-cost--read-before-apply).

This is the exact sequence used to bring the platform up from an empty AWS
account, in order. Commands are bash (Git Bash on Windows works). Run them from
the repo root unless a step says `cd`.

### Step 0: Tools and login (once)

You need **Terraform ≥ 1.14**, **AWS CLI v2**, **kubectl**, **helm** and the
**GitHub CLI** (`gh`), all logged in:

```bash
terraform version
aws sts get-caller-identity      # shows your account and IAM user
aws configure get region         # us-west-2
gh auth status                   # logged in to the repo's owner
```

### Step 1: A budget alert (once per account)

EKS bills by the hour, so set an email alert before creating anything. This one
emails you at 50 %, 80 % and 100 % of $20/month, and when the forecast passes $20:

```bash
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)
EMAIL=you@example.com            # your address

aws budgets create-budget --account-id "$ACCOUNT" \
  --budget '{"BudgetName":"devboard-monthly-20usd","BudgetLimit":{"Amount":"20","Unit":"USD"},"TimeUnit":"MONTHLY","BudgetType":"COST"}' \
  --notifications-with-subscribers "$(for t in 50:ACTUAL 80:ACTUAL 100:ACTUAL 100:FORECASTED; do
      printf '{"Notification":{"NotificationType":"%s","ComparisonOperator":"GREATER_THAN","Threshold":%s,"ThresholdType":"PERCENTAGE"},"Subscribers":[{"SubscriptionType":"EMAIL","Address":"%s"}]}\n' "${t#*:}" "${t%%:*}" "$EMAIL"
    done | paste -sd, | sed 's/^/[/;s/$/]/')"
```

### Step 2: Allow your IP

Only your IP can reach the EKS API, Argo CD and Grafana. The app itself is public.

```bash
curl -s https://checkip.amazonaws.com                 # e.g. 203.0.113.7
cp infra/eks/terraform.tfvars.example infra/eks/terraform.tfvars
# edit infra/eks/terraform.tfvars:  api_allowed_cidrs = ["203.0.113.7/32"]
```

`terraform.tfvars` is git-ignored. If your IP changes later, edit it and re-apply (step 4).

### Step 3: The Terraform state bucket (once per account)

A small versioned, encrypted S3 bucket that stores the main stack's state.
It is protected from `destroy`, so it survives between sessions (it costs cents).

```bash
cd infra/bootstrap
terraform init
terraform plan -out=bootstrap.tfplan        # 7 to add: the bucket + its settings
terraform apply bootstrap.tfplan
terraform output -raw backend_hcl > ../eks/backend.hcl
cd ../..
```

**What the S3 bucket is for.** Terraform keeps a record of everything it created
(the *state*). Keeping it in S3 instead of on your laptop means it is never lost,
every change is saved as a new version, and two runs can't change the cluster at
the same time.

| | |
|---|---|
| Name | `devboard-tfstate-<ACCOUNT_ID>-us-west-2` (the account id keeps it globally unique) |
| Holds | `devboard/eks/terraform.tfstate` (the EKS stack's state, ~400 KB) and, only while a plan/apply runs, `terraform.tfstate.tflock` |
| Locking | S3-native lock file (`use_lockfile = true`), so no DynamoDB table is needed |
| Safety | Versioning on, old versions kept 90 days, AES-256 encryption, all public access blocked, HTTPS-only bucket policy |
| Protection | `prevent_destroy`: neither `terraform destroy` nor a mistake can delete it |
| Cost | A few cents a month |

Look inside it:

```bash
BUCKET=$(terraform -chdir=infra/bootstrap output -raw state_bucket)
aws s3 ls s3://$BUCKET --recursive --human-readable      # the current state file
aws s3api list-object-versions --bucket $BUCKET \
  --query 'Versions[].[LastModified,Size,IsLatest]' --output table   # one version per apply
```

The bootstrap stack's own state (it only knows about this bucket) stays local in
`infra/bootstrap/terraform.tfstate`, which is git-ignored. Keep that file: you
need it to change or delete the bucket later.

![The Terraform state bucket in S3](docs/images/s3-state-bucket.png)

### Step 4: The cluster, network, RDS, ECR and Argo CD (~20 min)

```bash
cd infra/eks
terraform init -backend-config=backend.hcl   # add -reconfigure if it was ever inited elsewhere
terraform plan -out=eks.tfplan               # 103 to add on an empty account
terraform apply eks.tfplan                   # the meter starts here
```

What the 103 resources are: VPC over 2 AZs with 1 NAT gateway (24), EKS 1.36 and
its node group of 2 × m7i-flex.large (38), Pod Identity roles for the controllers (15),
2 ECR repos (4), GitHub OIDC role (3), RDS Postgres for prod (4), generated
passwords in Secrets Manager (8), and the Argo CD Helm release + root app.

### Step 5: Connect kubectl and watch Argo CD build the rest (~10 min)

```bash
$(terraform output -raw kubeconfig_command)  # aws eks update-kubeconfig --region us-west-2 --name devboard
kubectl get nodes                            # 2 nodes, Ready
kubectl -n argocd get applications           # wait until all 12 are Synced / Healthy
kubectl get pods -n dev; kubectl get pods -n staging; kubectl get pods -n prod
```

Argo CD installs everything else from git (`gitops/platform`): the load balancer
controller, cluster autoscaler, External Secrets, Envoy Gateway, Ollama (it pulls
the model by itself), Prometheus, Grafana, Loki, Alloy, and the three DevBoard
environments. Nothing is `kubectl apply`-ed by hand.

At this point the app runs, but on whatever image tags git had last. The next
steps build the current code and push it through the environments.

### Step 6: Let GitHub Actions push to ECR (once per apply)

These repo variables come from Terraform outputs. CI logs in to AWS with OIDC,
so no AWS keys are stored in GitHub.

```bash
gh variable set ECR_ENABLED  --body true
gh variable set AWS_REGION   --body us-west-2
gh variable set AWS_ROLE_ARN --body "$(terraform output -raw github_actions_role_arn)"
gh variable set ECR_REGISTRY --body "$(terraform output -raw ecr_registry)"
gh variable list
cd ../..
```

### Step 7: Run the pipeline: scan, build, push, deploy to dev

```bash
gh workflow run devsecops-pipeline.yml --ref main
gh run watch                                  # pick the run; all 8 stages should go green
```

Stage 8 commits the new image tag to `deploy/envs/dev/values.yaml`
(`chore(gitops): deploy <sha> to dev`). Argo CD sees that commit and rolls dev:

```bash
git pull
kubectl -n dev get deploy devboard-backend-deployment \
  -o jsonpath='{.spec.template.spec.containers[0].image}'   # .../devboard-backend:<sha>
```

### Step 8: Promote dev → staging → prod

Promotion never rebuilds: it re-scans the images dev is running and copies the
same image refs into the next environment's values file.

```bash
gh workflow run promote.yml --ref main -f target=staging
gh run watch                                  # then Argo CD rolls staging

gh workflow run promote.yml --ref main -f target=prod
# prod waits for you: open the run in GitHub → Review deployments → tick prod → Approve and deploy
gh run watch                                  # then Argo CD rolls prod (on RDS)
```

The git log is now the deploy log:
`deploy <sha> to dev` → `promote dev -> staging (<sha>)` → `promote staging -> prod (<sha>)`.

### Step 9: Open it

```bash
# The app (public). prod on :80, staging on :8081, dev on :8082
kubectl -n envoy-gateway-system get svc \
  -o jsonpath='{.items[?(@.spec.type=="LoadBalancer")].status.loadBalancer.ingress[0].hostname}'

# Argo CD and Grafana (your IP only), on the admin ALB
kubectl -n argocd get ingress argocd-server -o jsonpath='{.status.loadBalancer.ingress[0].hostname}'
```

| What | URL | User | Password |
|---|---|---|---|
| App, prod | `http://<app NLB>` | - | - |
| App, staging / dev | `http://<app NLB>:8081` / `:8082` | - | - |
| Argo CD | `http://<admin ALB>` | `admin` | command below |
| Grafana | `http://<admin ALB>/grafana/` | `admin` | command below |

```bash
# Argo CD password
kubectl -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d; echo
# Grafana password
aws secretsmanager get-secret-value --secret-id devboard/grafana/admin \
  --query SecretString --output text --region us-west-2
```

PowerShell has no `base64`, so decode the Argo CD password like this:

```powershell
[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String((kubectl -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}')))
```

Use `http://`, not `https://`: there is no certificate unless you set
`argocd_certificate_arn`, so the browser shows "Not secure".

### Step 10: Check it end to end

```bash
APP=http://<app NLB>
curl -s $APP/api/projects                # data from RDS (prod)
curl -s $APP/api/chat/status             # {"available":true,"model":"qwen2.5:1.5b","model_ready":true}
curl -sN -X POST $APP/api/chat -H 'Content-Type: application/json' \
  -d '{"message":"Which tasks are high priority?","project_id":1}'   # streams an answer (~30-45 s on CPU)
```

In Grafana: **Dashboards → Kubernetes / Compute Resources / Namespace (Pods)**,
and **Explore → Loki → `{namespace="prod"}`** for live logs.

### Step 11: Tear it down (end of every session)

Some AWS resources are created by **Kubernetes**, not Terraform: the two load
balancers (app NLB, admin ALB) and the EBS volumes behind Postgres, Prometheus,
Loki and Ollama. Remove those first, while the load balancer controller is still
running. Otherwise they are left behind and `terraform destroy` gets stuck on
the VPC.

**11a. Stop Argo CD from re-creating apps.** The root `platform` app has
self-heal on: delete a child app and it comes straight back. Pause it first:

```bash
kubectl -n argocd patch application platform --type json \
  -p '[{"op":"remove","path":"/spec/syncPolicy/automated"}]'
```

**11b. Delete the workload apps.** Their Argo CD finalizers delete the pods,
services and volumes (the StorageClass uses `reclaimPolicy: Delete`, so the EBS
disks go too):

```bash
kubectl -n argocd delete application devboard-dev devboard-staging devboard-prod \
  ollama kube-prometheus-stack loki alloy
kubectl -n argocd get applications          # wait until only these are left:
# aws-load-balancer-controller  cluster-autoscaler  envoy-gateway  external-secrets  platform
```

**11c. Delete the load balancers and wait until AWS confirms they are gone.**

```bash
kubectl -n envoy-gateway-system delete gateway devboard    # the app NLB
kubectl delete ingress -A --all                            # the admin ALB (Argo CD, Grafana)

# repeat until both print 0 (about 1-2 minutes)
aws elbv2 describe-load-balancers --region us-west-2 --query 'length(LoadBalancers)'
kubectl get pv --no-headers | wc -l
```

**11d. Destroy the stack** (about 15-20 minutes; the node group and the EKS
control plane take the longest):

```bash
cd infra/eks
terraform plan -destroy -out=destroy.tfplan   # 103 to destroy: exactly what step 4 created
terraform apply destroy.tfplan
terraform state list | wc -l                  # 0
cd ../..
```

**11e. Check nothing is left** (every number should be 0):

```bash
R=us-west-2
aws eks list-clusters --region $R --query 'length(clusters)'
aws rds describe-db-instances --region $R --query 'length(DBInstances)'
aws ecr describe-repositories --region $R --query 'length(repositories)'
aws ec2 describe-nat-gateways --region $R --filter Name=state,Values=available,pending --query 'length(NatGateways)'
aws ec2 describe-addresses --region $R --query 'length(Addresses)'
aws ec2 describe-volumes --region $R --query 'length(Volumes)'
aws elbv2 describe-load-balancers --region $R --query 'length(LoadBalancers)'
```

The S3 state bucket (step 3) and the budget (step 1) stay, on purpose: next
session you go straight to step 4. ECR repos are deleted, so run steps 4 → 8
again (until then, `gh variable delete ECR_REGISTRY` makes dev deploy from
Docker Hub, and the pipeline's ECR push would fail).

#### Removing everything (when you are done with the project)

After 11a-11e, run these from the repo root to leave nothing behind.

**The GitHub variables**, which point at the deleted ECR repos and IAM role:

```bash
for v in ECR_ENABLED AWS_REGION AWS_ROLE_ARN ECR_REGISTRY; do gh variable delete $v; done
```

**The budget:**

```bash
ACCOUNT=$(aws sts get-caller-identity --query Account --output text)
aws budgets delete-budget --account-id "$ACCOUNT" --budget-name devboard-monthly-20usd
```

**The S3 state bucket.** It is versioned, so every version and delete marker
must go before the bucket can be deleted, and `prevent_destroy` must be turned
off for this one run:

```bash
BUCKET=$(terraform -chdir=infra/bootstrap output -raw state_bucket)

# 1. Delete every stored version, then every delete marker (lock files leave these)
aws s3api delete-objects --bucket $BUCKET --delete "$(aws s3api list-object-versions --bucket $BUCKET \
  --query '{Objects: Versions[].{Key:Key,VersionId:VersionId}}' --output json)"
aws s3api delete-objects --bucket $BUCKET --delete "$(aws s3api list-object-versions --bucket $BUCKET \
  --query '{Objects: DeleteMarkers[].{Key:Key,VersionId:VersionId}}' --output json)"

# 2. Turn off prevent_destroy, destroy the bucket, then put the protection back
cd infra/bootstrap
sed -i 's/prevent_destroy = true/prevent_destroy = false/' main.tf
terraform plan -destroy -out=destroy.tfplan   # 7 to destroy: the bucket and its settings
terraform apply destroy.tfplan
git checkout main.tf                          # prevent_destroy = true again, git unchanged
cd ../..
```

If a `delete-objects` call fails with `Objects` set to `null`, there was nothing of
that kind to delete: go to the next command.

**Your kubeconfig** still has a context for the deleted cluster:

```bash
kubectl config delete-context arn:aws:eks:us-west-2:<ACCOUNT_ID>:cluster/devboard
```

The next run then starts again from step 1.

### If something goes wrong

Real problems hit on the first run, and the fix for each:

| Symptom | Cause | Fix |
|---|---|---|
| Stage 1 (gitleaks) fails on `k8s/06-secrets.yml` / `k8s/eks/03-secrets.yml` | Old, already-deleted demo manifests in git history held the password `devboard` | Verified false positives are listed by fingerprint in [`.gitleaksignore`](.gitleaksignore); any new leak still fails |
| Stage 7 fails with `Not authorized to perform sts:AssumeRoleWithWebIdentity` | The repo uses GitHub's **immutable OIDC subject** (`repo:owner@id/name@id:...`), the role trusted the classic one | Set `github_oidc_sub_prefix` in Terraform to `sub_claim_prefix` from `gh api repos/OWNER/REPO/actions/oidc/customization/sub`, then apply |
| `terraform plan` always wants to change `rds.force_ssl` | Static parameter on PG16, AWS stores it as `pending-reboot` | Already pinned with `apply_method = "pending-reboot"` in `infra/eks/rds.tf` |
| Argo CD says "Invalid username or password" with the right password | After 5 failed logins Argo CD rejects **every** attempt for 5 minutes | Wait 5 minutes without trying, then paste (don't type) the password. Each failed try restarts the timer |
| Apps come back right after `kubectl delete application` | The root `platform` app has self-heal on and re-creates its children | Remove its automated sync first (step 11a) |
| `terraform destroy` hangs on the VPC or subnets | Load balancers or EBS volumes made by Kubernetes still exist | Delete them while the cluster is up (steps 11b-11c), or remove them in the EC2 console, then re-run destroy |
| `kubectl` or Argo CD times out | Your public IP changed | Update `api_allowed_cidrs` in `terraform.tfvars`, `terraform apply` |
| The AI assistant shows offline | The model is still downloading, or the env runs images older than the assistant | `curl <env>/api/chat/status`: `model_ready:false` means wait; a 404 means promote newer images (steps 7-8) |
| Local: backend loops on "waiting for postgres", Postgres logs `password authentication failed` | An old `pgdata` volume keeps the password it was created with; `.env` is only read on first init | `docker compose down -v` (wipes local data), or `docker exec devboard-postgres psql -U postgres -c "ALTER USER postgres PASSWORD '<value from .env>'"` |

More detail per part: [docs/infra.md](docs/infra.md) (runbook) →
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
