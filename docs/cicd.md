# CI/CD and GitOps promotion (Phase 3)

Two workflows replace the nine older ones:

| Workflow | Trigger | What it does |
|---|---|---|
| `.github/workflows/pipeline.yml` | PR to `main`, push to `main` | Tests and scan gates, then build, then the image scan gate, then push, then bump **dev** |
| `.github/workflows/promote.yml` | Manual (Actions → Promote → Run) | Copies the image tags **dev → staging** or **staging → prod** after a fresh re-scan |

CI never runs `kubectl`. It only commits image tags to git, and ArgoCD pulls them into the cluster.

```
PR ──► backend ─┐
       frontend ┼─► image (build → Trivy gate) ──X (PRs stop here, nothing pushed)
       secrets  │
       dockerfile┘
main ─► same ──────► image ──► push Docker Hub (+ ECR) ──► deploy-dev: commit deploy/envs/dev
                                                                     │
Promote(staging) ── re-scan ─► commit deploy/envs/staging            │  ArgoCD syncs
Promote(prod)  ── re-scan ─► ⏸ approval ─► commit deploy/envs/prod   ▼  each env
```

## Gates

| Gate | Blocks? | Rule |
|---|---|---|
| `go vet`, `go test -race` | yes | |
| govulncheck | yes | Fails only when a vulnerable function is **reachable** |
| vitest, `vite build` | yes | |
| `npm audit --omit=dev` | yes | HIGH+ in production deps |
| gitleaks | yes | Any secret in the pushed / PR commits |
| hadolint | yes, on `error` | Warnings are shown but don't block |
| **Trivy image scan** | **yes** | CRITICAL/HIGH **with a fix available** (`ignore-unfixed`) |
| golangci-lint, ESLint, gosec, npm audit (dev deps) | advisory | gosec and Trivy (incl. MEDIUM) upload SARIF to *Security → Code scanning* |

The image is built once, loaded into the runner, scanned, and only then pushed, so the scanned image is the one that ships. This closes **H5** from the [Phase 1 report](security/phase1-vulnerability-report.md).

To accept a CVE you can't fix yet, add it to `.trivyignore` with an `exp:` date and a reason.

## Environments and tags

`deploy/envs/<env>/values.yaml` holds the backend and frontend images for each environment, as Helm overrides for `devboard-chart`. The git history of these files is the deploy log, and rolling back means `git revert` of the bump commit.

- Tags are the 7-char commit SHA. `latest` is never pushed and `scripts/gitops-set-image.sh` refuses to write it.
- Until Phase 6 points ArgoCD at the Helm chart, `deploy-dev` also bumps the legacy `k8s/eks/*-deployment.yml` that the live ArgoCD app tracks.
- All writers to `main` share the `gitops-main` concurrency group, and `scripts/gitops-commit.sh` rebases and retries if `main` moved.

## One-time GitHub setup

1. **Secrets** (Settings → Secrets and variables → Actions): `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN` (a Docker Hub access token with *Read & Write* scope, not your password).
2. **Environments** (Settings → Environments): create `dev`, `staging`, `prod`.
   On **prod**, tick *Required reviewers* (yourself) and restrict *Deployment branches* to `main`. Required reviewers are free on public repos.
3. **Workflow permissions** (Settings → Actions → General): *Read and write permissions*, so the bot can commit tag bumps.
4. If you add branch protection on `main`, allow `github-actions[bot]` to bypass it, or the tag-bump pushes will be rejected.

## Enabling ECR (after Phase 4)

The ECR steps are wired up but skipped until you set these repository **variables**:

| Variable | Example |
|---|---|
| `ECR_ENABLED` | `true` |
| `AWS_REGION` | `ap-south-1` |
| `AWS_ROLE_ARN` | `arn:aws:iam::<acct>:role/devboard-github-actions` |

Auth uses GitHub OIDC (`id-token: write`), so no AWS keys are stored in GitHub. Phase 4's Terraform will create the OIDC provider, the role (trusting only `repo:onkarghugare08/devboard-starter:ref:refs/heads/main`), and the `devboard-backend` / `devboard-frontend` repos with immutable tags and a lifecycle policy.

> 💰 ECR private storage costs $0.10/GB-month (small amounts are covered by AWS free-plan credits). Our images are ~20–40 MB each, so the lifecycle policy (keep the last ~10) keeps this at roughly zero.

## Promoting

Actions → **Promote** → Run workflow (branch `main`) → target `staging` or `prod`.
The job summary shows what moves. A promotion to prod waits for your approval. If the target already runs those images, the workflow does nothing.
