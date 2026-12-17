# The app on EKS: Helm + Argo CD (Phase 5)

Phase 4 built the cluster and the platform controllers. Phase 5 deploys the app
itself to three namespaces (`dev`, `staging`, `prod`) and a shared Ollama. All of
it comes from git through Argo CD. Nothing is `kubectl apply`-ed by hand.

```
terraform apply ─► Argo CD ─► root app "platform" (gitops/platform)
                                 │ wave 0  LB Controller, Cluster Autoscaler, ESO, Envoy Gateway, StorageClass gp3
                                 │ wave 1  ClusterSecretStore, Ollama (ns ollama)
                                 │ wave 2  Gateway (NLB), Ollama NetworkPolicy
                                 │ wave 3  AppProject "devboard" + Applications:
                                 ▼
            devboard-dev        devboard-staging        devboard-prod
            ns dev   :8082      ns staging   :8081      ns prod   :80
            in-cluster PG       in-cluster PG           RDS (TLS)  + HPA/PDB
```

## Values layering

Each Application renders `devboard-chart` with:

| Layer | File | Written by |
|---|---|---|
| 1 | `devboard-chart/values.yaml` | chart defaults, still the Kind setup |
| 2 | `devboard-chart/values-eks.yaml` | shared EKS settings: ClusterIP + HTTPRoute, gp3, External Secrets, NetworkPolicies, Ollama URL |
| 3 | `deploy/envs/<env>/values.yaml` | **CI** (dev image tags) and **promote.yml** (staging/prod). Prod also turns on HPAs |
| 4 | `valuesObject` (prod only) | **Terraform** (GitOps bridge): RDS host, `sslmode=require`, RDS secret ARN |

Layer 4 keeps the RDS endpoint and secret ARN out of git. They change on every
`terraform apply` from scratch, and Terraform already knows them.

## Secrets: nothing in git

```
AWS Secrets Manager                     ExternalSecret (ns <env>)        Secret devboard-secrets
devboard/dev/postgres      {username,   ──►  template, urlquery  ──►     POSTGRES_USER
devboard/staging/postgres   password}                                     POSTGRES_PASSWORD
rds!db-… (RDS-managed, prod)                                              POSTGRES_URL
```

- The ESO template URL-encodes the user and password into `POSTGRES_URL`.
  RDS-generated passwords can contain `: # ? %`, which would break a raw URL.
- The backend reads `POSTGRES_URL` only. The in-cluster Postgres reads `POSTGRES_USER` and `POSTGRES_PASSWORD`.
- On Kind (`secrets.source: inline`) the chart renders the same three keys from `--set secrets.POSTGRES_PASSWORD=…`.

## Prod database (RDS)

- **TLS**: RDS has `rds.force_ssl=1`, so prod uses `sslmode=require` (encrypted
  but not CA-verified). Full verification (`verify-full` plus the RDS CA bundle) is a later improvement.
- **Schema**: RDS starts empty. `templates/schema-job.yaml` runs `init/` SQL with
  `psql` as an Argo CD **Sync hook in wave -1**. It runs after the ExternalSecret
  and SQL ConfigMap (wave -2) and before the backend (wave 0), on every sync. Plain
  Helm runs it as a `post-install,post-upgrade` hook instead.
- **Idempotent SQL**: the schema uses `IF NOT EXISTS` and `DROP TRIGGER IF EXISTS`. The
  seed inserts tasks only when the table is empty, so re-runs never duplicate rows.
- With `enable_rds = false`, Terraform passes an empty host, creates
  `devboard/prod/postgres`, and prod falls back to an in-cluster Postgres.

## Hardening (closes Phase 1 finding H4)

| | backend | frontend | postgres (EKS) | schema Job |
|---|---|---|---|---|
| non-root | 65532 | 101 | 70 | 70 |
| read-only root FS | ✅ | ✅ (`emptyDir` for `conf.d`, `/tmp`) | ✅ (`emptyDir` for the socket dir, `/tmp`) | ✅ |
| drop ALL caps, no privilege escalation, seccomp RuntimeDefault | ✅ | ✅ | ✅ | ✅ |
| probes | startup / readiness / liveness on `/health` | `/healthz` | `pg_isready` | — |
| SA token not mounted | ✅ | ✅ | ✅ | ✅ |

**NetworkPolicies** (ingress allow-list, default-deny per namespace), enforced by
the VPC CNI (`enableNetworkPolicy` in `infra/eks/eks.tf`):

```
envoy-gateway-system ──► frontend :4173 ──► backend :8080 ──► postgres :5432
                                              └──────────► ollama :11434 (ns ollama, backends of dev/staging/prod only)
```

Egress is left open (DNS, RDS, Ollama across namespaces).

The **AppProject `devboard`** limits the Applications to this repo and the three
env namespaces. The only cluster-scoped kind it allows is `Namespace`.

## Autoscaling

- **Prod**: HPA on backend and frontend (2–4 pods, 70% CPU of a 50m request), plus a
  PDB with `minAvailable: 1`. Draining a node (Cluster Autoscaler scale-down, node upgrades) keeps one pod serving.
- **Nodes**: Cluster Autoscaler (Phase 4) adds `m7i-flex.large` nodes when pods are Pending, up to 3.
- dev/staging: 1 replica each, to save RAM.

## Ollama

One shared instance (`otwld/ollama` chart 1.98.0, Ollama 0.40.23) in namespace `ollama`:
- `qwen2.5:1.5b` is pulled into a 10 GiB gp3 PVC on first start, which takes a few minutes. Until
  then the assistant shows offline and the rest of the app works.
- Requests 1 CPU / 2 GiB, limit 4 GiB, CPU only. It's shared across all three envs
  instead of one per env: a dedicated node group would add cost for no gain at this size.
- Image is large (~9 GiB uncompressed), hence the 40 GiB node disks.

## Chat streaming through the NLB

Envoy's default route timeout is 15 s, which would cut long answers off mid-stream. The
HTTPRoute gives `/api/chat` its own rule with `timeouts.request: 180s`, matching
nginx's `proxy_read_timeout`.

## Runbook

```bash
# after terraform apply (docs/infra.md), with -var gitops_revision=<this branch> until merged
kubectl -n argocd get applications
#   platform, aws-load-balancer-controller, cluster-autoscaler, external-secrets,
#   envoy-gateway, ollama, devboard-dev, devboard-staging, devboard-prod -> Synced / Healthy

kubectl -n prod get externalsecret,secret devboard-secrets   # SecretSynced
kubectl -n prod logs job/devboard-schema                     # "schema up to date" (RDS only)
kubectl -n ollama logs deploy/ollama | grep -i pull           # model download

NLB=$(kubectl -n envoy-gateway-system get gateway devboard -o jsonpath='{.status.addresses[0].value}')
curl -s http://$NLB/api/health          # prod
curl -s http://$NLB:8081/api/health     # staging
curl -s http://$NLB:8082/api/health     # dev
```

**Before `terraform destroy`**, delete the app Applications first. Their PVCs
(Postgres, Ollama) are EBS volumes outside Terraform:

```bash
kubectl -n argocd delete application devboard-dev devboard-staging devboard-prod ollama kube-prometheus-stack loki
kubectl get pvc -A    # wait until empty
```

## Rendering locally

```bash
helm template devboard devboard-chart -f devboard-chart/values-eks.yaml -f deploy/envs/dev/values.yaml
helm template devboard devboard-chart -f devboard-chart/values-eks.yaml -f deploy/envs/prod/values.yaml \
  --set database.mode=external,database.host=x.rds.amazonaws.com,database.sslmode=require
helm upgrade --install devboard devboard-chart --set secrets.POSTGRES_PASSWORD='…'   # Kind, unchanged
```

## Known limits / next

- **RDS password rotation**: ESO refreshes the Secret hourly, but running pods keep the
  old `POSTGRES_URL` until they restart. RDS rotates every 7 days. A daily teardown
  never hits that, but a long-lived cluster would need Stakater Reloader (or a restart) after rotation.
- The prod app connects as the RDS master user. A least-privilege app role is a later improvement.
- Metrics, logs, dashboards and alerts: see [observability.md](observability.md) (Phase 6).
