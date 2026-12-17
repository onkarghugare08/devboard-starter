# CI/CD and GitOps promotion (Phase 3)

The pipeline is one orchestrator, `devsecops-pipeline.yml`, that runs eight stage
workflows **strictly in order**. Each stage is its own file, so it shows up as a
separate box in the Actions graph. A failed stage stops every stage after it.

```
 PR / push to main
        │
 ┌──────▼───────────────┐
 │ 1 Secrets scan       │ gitleaks ─────────────────────────────── 01-secrets-scan.yml
 ├──────────────────────┤
 │ 2 Dependency scan    │ govulncheck · npm audit ─────────────── 02-dependency-scan.yml
 ├──────────────────────┤
 │ 3 Code scan + tests  │ go vet/test · gosec · vitest · build ── 03-code-scan.yml
 ├──────────────────────┤
 │ 4 Dockerfile lint    │ hadolint ────────────────────────────── 04-dockerfile-lint.yml
 ├──────────────────────┤
 │ 5 Docker build       │ image → .tar artifact ───────────────── 05-docker-build.yml
 ├──────────────────────┤
 │ 6 Trivy image scan   │ CRITICAL/HIGH gate on that .tar ─────── 06-image-scan.yml
 └──────┬───────────────┘
        │  PRs stop here: nothing is pushed
 ┌──────▼───────────────┐
 │ 7 Docker push        │ same .tar → Docker Hub (+ ECR/OIDC) ─── 07-docker-push.yml
 ├──────────────────────┤
 │ 8 GitOps deploy dev  │ commit deploy/envs/dev ──────────────── 08-deploy-dev.yml
 └──────┬───────────────┘
        ▼ ArgoCD syncs dev

 promote.yml (manual):  dev ─re-scan─► staging ─re-scan─► ⏸ approval ─► prod
```

CI never runs `kubectl`. It only commits image tags to git, and ArgoCD pulls them.

## Stages and gates

| # | Stage | Blocks on | Advisory (reported, never blocks) |
|---|---|---|---|
| 1 | Secrets scan | any secret in the pushed / PR commits (gitleaks) | |
| 2 | Dependency scan | reachable Go vuln (govulncheck); HIGH+ in prod npm deps | npm audit on dev deps |
| 3 | Code scan + tests | `go vet`, `go test -race`, vitest, `vite build` | gosec (SARIF), golangci-lint, ESLint |
| 4 | Dockerfile lint | hadolint `error` | hadolint warnings |
| 5 | Docker build | build failure | |
| 6 | **Trivy image scan** | **CRITICAL/HIGH with a fix available** | full report incl. MEDIUM (SARIF) |
| 7 | Docker push | push failure | |
| 8 | GitOps deploy | commit/push failure | |

SARIF results show up under *Security → Code scanning*.

Stage 5 builds each image **once** and saves it as a tarball artifact. Stage 6
scans that tarball and stage 7 pushes it, so the scanned image is the one
that ships. This closes **H5** from the [Phase 1 report](security/phase1-vulnerability-report.md).

To accept a CVE you can't fix yet, add it to `.trivyignore` with an `exp:` date and a reason.

## Environments and tags

`deploy/envs/<env>/values.yaml` holds the backend and frontend images for each environment, as Helm overrides for `devboard-chart`. The git history of these files is the deploy log, and rolling back means `git revert` of the bump commit.

- Tags are the 7-char commit SHA. `latest` is never pushed and `scripts/gitops-set-image.sh` refuses to write it.
- Argo CD's `devboard-dev` Application (gitops/platform) renders `devboard-chart` with `deploy/envs/dev/values.yaml`. Since Phase 6, `deploy-dev` no longer touches the legacy `k8s/eks/` manifests.
- All writers to `main` share the `gitops-main` concurrency group, and `scripts/gitops-commit.sh` rebases and retries if `main` moved.

## One-time GitHub setup

1. **Secrets** (Settings → Secrets and variables → Actions): `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN` (a Docker Hub access token with *Read & Write* scope, not your password).
2. **Environments** (Settings → Environments): create `dev`, `staging`, `prod`.
   On **prod**, tick *Required reviewers* (yourself) and restrict *Deployment branches* to `main`. Required reviewers are free on public repos.
3. **Workflow permissions** (Settings → Actions → General): *Read and write permissions*, so the bot can commit tag bumps.
4. If you add branch protection on `main`, allow `github-actions[bot]` to bypass it, or the tag-bump pushes will be rejected.

## Enabling ECR (after Phase 4)

By default CI pushes only to Docker Hub, and the cluster pulls from there. That's
fine for Kind, but on EKS it's better to pull from **Amazon ECR**: images stay inside
AWS (faster pulls, no Docker Hub rate limits), and ECR scans them on push. The steps
are wired up, and these repository **variables** switch them on
(`cd infra/eks` after `terraform apply`):

| Variable | Value | What it turns on |
|---|---|---|
| `ECR_ENABLED` | `true` | stage 7 also pushes each scanned image to ECR |
| `AWS_REGION` | `us-west-2` | |
| `AWS_ROLE_ARN` | `terraform output -raw github_actions_role_arn` | the role CI assumes through OIDC |
| `ECR_REGISTRY` | `terraform output -raw ecr_registry` | stage 8 writes **ECR** image refs into `deploy/envs/dev`, so the cluster pulls from ECR |

```bash
gh variable set ECR_ENABLED  --body true
gh variable set AWS_REGION   --body us-west-2
gh variable set AWS_ROLE_ARN --body "$(terraform output -raw github_actions_role_arn)"
gh variable set ECR_REGISTRY --body "$(terraform output -raw ecr_registry)"
```

Then re-run the pipeline on `main` (or push), so the current commit's images land in
ECR and dev switches to them. Staging and prod switch the next time you promote,
because promotion copies the exact image ref, registry included. The promote job logs
in to ECR (same OIDC role, read access) to check and re-scan the images.

- Leave `ECR_REGISTRY` unset to keep deploying from Docker Hub, e.g. after
  `terraform destroy`, or when you only use Kind. Stage 8 refuses to write ECR refs if
  `ECR_ENABLED` isn't `true`, so it never points at images that weren't pushed.
- The EKS nodes can already pull from ECR: the managed node group role has
  `AmazonEC2ContainerRegistryReadOnly`. No image pull secret is needed.
- **ECR is gone after `terraform destroy`.** `deploy/envs/*` still point at ECR, so
  after the next `apply` the images are missing until CI runs again. Before the
  next session, either re-run the pipeline once (after the apply, because it pushes to
  the new repos) or unset `ECR_REGISTRY` and let CI write Docker Hub refs.

Auth uses GitHub OIDC (`id-token: write`), so no AWS keys are stored in GitHub. Phase 4's Terraform creates the OIDC provider, the role `devboard-github-ecr-push` (trusting only `repo:onkarghugare08/devboard-starter:ref:refs/heads/main`), and the `devboard-backend` / `devboard-frontend` repos with immutable tags and a lifecycle policy.

> 💰 ECR private storage costs $0.10/GB-month (small amounts are covered by AWS free-plan credits). Our images are ~20–40 MB each, so the lifecycle policy (keep the last ~10) keeps this at roughly zero.

## Promoting

Actions → **Promote** → Run workflow (branch `main`) → target `staging` or `prod`.
The job summary shows what moves. A promotion to prod waits for your approval. If the target already runs those images, the workflow does nothing.
