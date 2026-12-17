# AWS infrastructure with Terraform (Phase 4)

Everything AWS-side for DevBoard is code under `infra/`. It replaces the
`eksctl` steps in README_EKS.md §1–3.

```
infra/
├── bootstrap/        # one-time: S3 bucket for Terraform state (local state)
└── eks/              # the platform (state in S3, S3-native locking)
    ├── vpc.tf          VPC: 2 AZs × public / private / database subnets, 1 NAT
    ├── eks.tf          EKS 1.36, managed node group (Spot, AL2023), addons
    ├── pod-identity.tf IAM roles for EBS CSI, LB Controller, Cluster Autoscaler, External Secrets
    ├── ecr.tf          devboard-backend / devboard-frontend (immutable tags, scan on push)
    ├── github-oidc.tf  GitHub Actions → AWS role that can only push to those 2 repos
    ├── rds.tf          prod RDS Postgres 16 + Secrets Manager passwords for dev/staging
    └── argocd.tf       Argo CD (Helm) + the root app-of-apps
gitops/
└── platform/         # Helm chart of Argo CD Applications, synced from git
    ├── aws-load-balancer-controller.yaml
    ├── cluster-autoscaler.yaml
    ├── external-secrets.yaml
    ├── cluster-secret-store.yaml   (ESO -> AWS Secrets Manager)
    ├── envoy-gateway.yaml          (Gateway API + Envoy Gateway, Helm OCI chart)
    ├── gateway.yaml                (shared app Gateway -> internet-facing NLB)
    ├── argocd-ingress.yaml         (Argo CD UI -> internet-facing ALB)
    ├── storageclass.yaml           (default gp3, encrypted)            Phase 5
    ├── ollama.yaml                 (shared LLM, ns ollama)              Phase 5
    ├── devboard.yaml               (AppProject + devboard-dev/staging/prod) Phase 5
    ├── monitoring.yaml, logging.yaml, monitoring-ingress.yaml,
    │   devboard-alerts.yaml, devboard-dashboard.yaml   (Prometheus, Grafana, Loki, Alloy) Phase 6
```

## Public endpoints (both internet-facing)

```
                    Internet
          ┌────────────┴─────────────────────────┐
  ALB  devboard-admin                     NLB  devboard-app
  (only your IP: argocd allowedCidrs)     (open to everyone)
          │ :80 (or :443 with ACM cert)    │ :80      │ :8081      │ :8082
          ▼                                ▼          ▼            ▼
   argocd-server               Envoy Gateway "devboard" (envoy-gateway-system)
                                 listener prod   staging        dev
                                   │ HTTPRoute (devboard-chart, gateway.enabled)
                                   ▼
                          frontend Service (ns prod / staging / dev) ──/api──► backend
```

| | How it's created | Who can reach it |
|---|---|---|
| **Argo CD ALB** | `Ingress` class `alb` → AWS Load Balancer Controller | `var.argocd_allowed_cidrs` (defaults to `api_allowed_cidrs`, your IP) |
| **App NLB** | Envoy Gateway `Service type: LoadBalancer`, with LBC annotations from the `EnvoyProxy` | anyone, on ports 80 (prod), 8081 (staging) and 8082 (dev) |

- One NLB serves every environment through one listener per port, so you don't need a domain, DNS or a second NLB. Each listener only accepts the HTTPRoute from its own namespace.
- The Argo CD ALB is HTTP-only unless you set `argocd_certificate_arn` (an ACM cert for a domain you own); then it serves HTTPS and redirects HTTP. Because it's HTTP by default, it's IP-restricted. Change the admin password after first login.
- The `argocd` CLI through the ALB needs `--grpc-web`: `argocd login <alb-dns> --grpc-web --plaintext`.

```bash
# URLs (about 2-3 min after Argo CD syncs the controllers)
kubectl -n argocd get ingress argocd-server -o jsonpath='{.status.loadBalancer.ingress[0].hostname}'
kubectl -n envoy-gateway-system get gateway devboard -o jsonpath='{.status.addresses[0].value}'
```

Phase 5 attaches the app routes ([gitops-apps.md](gitops-apps.md)). If the NLB
answers 404, Envoy is up but that env's HTTPRoute isn't attached yet.

## GitOps bootstrap (Argo CD)

Terraform installs **only** Argo CD and **one** root Application. Everything
else in the cluster comes from git:

```
terraform apply
   └─ helm: argo-cd ─────────────► Argo CD running in ns argocd
   └─ helm: argocd-apps ─────────► Application "platform"  (path gitops/platform)
                                        │  values from Terraform: cluster name, region, vpcId
                                        ▼
                         ┌──────────────┼──────────────────┐
              aws-load-balancer-   cluster-autoscaler   external-secrets ──► ClusterSecretStore
              controller                                                    aws-secrets-manager
                 (Pod Identity roles from pod-identity.tf: no keys anywhere)

Phase 5 adds Ollama and the devboard-dev / staging / prod Applications, using
deploy/envs/<env>/values.yaml, which CI and promote.yml write. See gitops-apps.md.
```

Terraform knows things git can't, like the VPC id. It passes them to the root
app as Helm values (the "GitOps bridge" pattern). To upgrade a controller,
bump its version in `gitops/platform/values.yaml` and push.

> Argo CD tracks `var.gitops_revision` (default `main`). Until the phase
> branches are merged, apply with `-var gitops_revision=phase3-cicd`, or
> whichever branch you're on, otherwise `gitops/platform` won't exist yet.

## What gets built

| Piece | Choice | Why |
|---|---|---|
| Network | `10.20.0.0/16`, 2 AZs, **one** NAT gateway | EKS needs 2 AZs; one NAT halves NAT cost (not AZ-redundant) |
| Cluster | EKS **1.36**, public API **locked to your IP**, private endpoint on | matches the Kind cluster; no open API |
| Access | EKS access entries (no `aws-auth` ConfigMap); you are admin | modern, auditable |
| Secrets at rest | EKS envelope encryption with KMS (module default) | Kubernetes Secrets encrypted in etcd |
| Nodes | 2–4 × 8 GiB (`t3.large`/`t3a.large`/`m5.large`/`m6i.large`), **Spot**, 40 GiB gp3, IMDSv2 hop-limit 1 | Ollama + Prometheus need the RAM; Spot is ~70% cheaper; pods can't steal node creds |
| Addons | vpc-cni, kube-proxy, coredns, pod-identity-agent, **EBS CSI**, **metrics-server** | storage for Postgres/Ollama; metrics for HPA |
| Controller IAM | **EKS Pod Identity**, one role per controller | least privilege, no node-wide permissions; IRSA disabled |
| Registry | ECR, **IMMUTABLE** tags, scan on push, keep last 15 | a scanned SHA tag can never be replaced |
| CI → AWS | GitHub **OIDC** role, trusted only for `main` of this repo, ECR push only | no AWS keys in GitHub |
| Prod DB | RDS Postgres 16 `db.t4g.micro`, encrypted, private, TLS forced, password **managed by RDS in Secrets Manager** | no password in state or git |
| Dev/staging DB | in-cluster Postgres (Phase 5); passwords generated here into Secrets Manager `devboard/<env>/postgres` | External Secrets Operator syncs them |
| GitOps | **Argo CD** via Helm + root app-of-apps; controllers synced from `gitops/platform` | cluster state lives in git, Terraform stays thin |
| State | S3, versioned, encrypted, TLS-only, `use_lockfile` | no DynamoDB table needed |

Controllers are **not** installed by Terraform. Argo CD installs them from `gitops/platform`, using
these exact ServiceAccounts, which the Pod Identity roles are bound to:

| Controller | Namespace / ServiceAccount |
|---|---|
| AWS Load Balancer Controller | `kube-system/aws-load-balancer-controller` |
| Cluster Autoscaler | `kube-system/cluster-autoscaler` |
| External Secrets Operator | `external-secrets/external-secrets` |
| EBS CSI (EKS addon, already wired) | `kube-system/ebs-csi-controller-sa` |

## 💰 Cost — read before `apply`

Rough on-demand prices for **ap-south-1**, Dec 2026. Check the AWS Pricing Calculator for exact numbers.

| Item | ~$/hour | ~$/month (24×7) |
|---|---|---|
| EKS control plane | 0.10 | 73 |
| NAT gateway (+ its public IPv4) | 0.06 | 45 |
| 2 × 8 GiB Spot nodes | 0.06 | 44 |
| Node EBS 2 × 40 GiB gp3 | 0.01 | 7 |
| RDS db.t4g.micro + 20 GiB | 0.025 | 18 |
| KMS key, 3 secrets, logs, ECR | — | ~4 |
| EBS for PVCs: Ollama 10 GiB + 2 × 1 GiB Postgres (Phase 5) | — | ~1 |
| EBS for Prometheus 10 GiB + Loki 10 GiB (Phase 6) | — | ~1.6 |
| 3rd Spot node if the autoscaler needs it (Phase 6 load) | 0.03 | ~22 |
| ALB for Argo CD (+ LCUs) | 0.025 | 18 |
| NLB for the app (+ LCUs) | 0.025 | 18 |
| **Total** | **≈ 0.31** | **≈ 225** |

**This is not free tier.** EKS has no free tier. AWS Free Plan credits will cover it, but at about $7.50/day if left running.

- **Tear it down when you're done for the day** (`terraform destroy`, about 15 min). Re-creating takes about 20 min. Only the state bucket is kept, at a few cents.
- `enable_nat_gateway = false` saves about $40/month: nodes move to public subnets with public IPs, still behind security groups.
- `enable_rds = false` saves about $18/month while you're only working on dev.

## Runbook

Prereqs: Terraform ≥ 1.14, AWS CLI v2, credentials for an IAM user/role with admin rights.

```bash
# 1. state bucket (once per account)
cd infra/bootstrap
terraform init
terraform apply                              # creates devboard-tfstate-<acct>-ap-south-1
terraform output -raw backend_hcl > ../eks/backend.hcl

# 2. the platform
cd ../eks
cp terraform.tfvars.example terraform.tfvars # set api_allowed_cidrs to your IP/32
terraform init -backend-config=backend.hcl
terraform plan -out=tfplan                   # expect ~95 resources to add
terraform apply tfplan                       # ~20 min

# 3. kubectl
$(terraform output -raw kubeconfig_command)
kubectl get nodes

# 4. Argo CD UI
kubectl -n argocd get applications          # platform + 3 controllers -> Synced/Healthy
kubectl -n argocd port-forward svc/argocd-server 8080:443
kubectl -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d

# 5. turn on ECR in CI (GitHub → Settings → Secrets and variables → Variables)
#    ECR_ENABLED=true  AWS_REGION=ap-south-1  AWS_ROLE_ARN=$(terraform output -raw github_actions_role_arn)

# 6. end of day: delete the app Applications (their PVCs are EBS volumes) and
#    load balancers first.
kubectl -n argocd delete application devboard-dev devboard-staging devboard-prod ollama kube-prometheus-stack loki
kubectl get pvc -A                                              # wait until empty
#    Then the load balancers. The LB Controller creates them
#    outside Terraform, and they would block deleting the VPC.
kubectl get ingress,svc -A | grep -iE 'ingress|LoadBalancer'   # delete these (or their Argo CD apps)
aws elbv2 describe-load-balancers --region ap-south-1 --query 'LoadBalancers[].LoadBalancerName'   # wait until empty
terraform destroy
```

If your IP changes, the API will time out. Update `api_allowed_cidrs` and `terraform apply`.

## Things the app must change for prod (done in Phase 5, see [gitops-apps.md](gitops-apps.md))

- **TLS to RDS**: `rds.force_ssl=1`, so the prod `POSTGRES_URL` needs `sslmode=require`. Compose uses `sslmode=disable`.
- **RDS user**: the master user is `devboard_admin`. Its password comes from the RDS-managed secret (`terraform output rds_master_secret_arn`) through External Secrets. A dedicated least-privilege app user is a later improvement.
- **Schema**: RDS starts empty, so `init/` SQL must run as a Helm hook Job.

## Security scan

`checkov -d infra --framework terraform`: 91 passed. Every intentional exception
is an inline `#checkov:skip=<id>:<reason>` next to the resource. They are cost
trade-offs: Multi-AZ, KMS CMKs, Performance Insights, S3 replication, and short log
retention. The remaining open item is `CKV_TF_1` (pin modules by commit hash):
modules are pinned to exact registry versions instead.
