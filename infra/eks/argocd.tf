# GitOps bootstrap: Terraform installs ONLY Argo CD and one root Application.
# Everything else in the cluster (controllers, Ollama and the app) is
# synced by Argo CD from git, under gitops/.
#
# Terraform knows things git can't (VPC id, role ARNs), so it hands them to the
# root app as Helm values. This is the "GitOps bridge" pattern.

locals {
  # Values the platform chart (gitops/platform) needs from this stack.
  gitops_bridge_values = {
    cluster = {
      name   = module.eks.cluster_name
      region = var.region
      vpcId  = module.vpc.vpc_id
    }
    argocd = {
      # Admin console: default to the same CIDRs allowed on the EKS API.
      allowedCidrs   = length(var.argocd_allowed_cidrs) > 0 ? var.argocd_allowed_cidrs : var.api_allowed_cidrs
      certificateArn = var.argocd_certificate_arn
    }
    # Prod database. Empty when enable_rds = false: prod then runs an
    # in-cluster Postgres like dev/staging (gitops/platform devboard.yaml).
    rds = {
      host      = var.enable_rds ? aws_db_instance.prod[0].address : ""
      secretArn = var.enable_rds ? aws_db_instance.prod[0].master_user_secret[0].secret_arn : ""
    }
    repo = {
      url            = var.gitops_repo_url
      targetRevision = var.gitops_revision
    }
  }
}

resource "helm_release" "argocd" {
  count = var.enable_argocd ? 1 : 0

  name             = "argocd"
  namespace        = "argocd"
  create_namespace = true

  repository = "https://argoproj.github.io/argo-helm"
  chart      = "argo-cd"
  version    = "10.20.12"

  wait    = true
  timeout = 900

  values = [yamlencode({
    # Lean install: no Dex SSO, no notifications controller.
    dex           = { enabled = false }
    notifications = { enabled = false }

    configs = {
      params = {
        # Reconcile every 3 min (default); CI commits are picked up within that.
        "timeout.reconciliation" = "180s"
        # TLS terminates at the ALB (gitops/platform/templates/argocd-ingress.yaml).
        "server.insecure" = true
      }

      # Envoy Gateway's chart is published as an OCI artifact.
      repositories = {
        envoy-gateway = {
          name      = "envoy-gateway"
          type      = "helm"
          url       = "docker.io/envoyproxy"
          enableOCI = "true"
        }
      }
    }

    server = {
      # Internet-facing ALB comes from the Ingress in gitops/platform, once
      # the AWS Load Balancer Controller (also from gitops/platform) is running.
      service = { type = "ClusterIP" }
    }

    controller = {
      resources = {
        requests = { cpu = "100m", memory = "256Mi" }
        limits   = { memory = "1Gi" }
      }
    }
    repoServer = {
      resources = {
        requests = { cpu = "50m", memory = "128Mi" }
        limits   = { memory = "512Mi" }
      }
    }
  })]

  # Nodes (and the creator's access entry) must exist before Helm can install.
  depends_on = [module.eks]
}

# The root "app of apps": a Helm chart in git that renders one Argo CD
# Application per platform controller.
resource "helm_release" "argocd_root_app" {
  count = var.enable_argocd ? 1 : 0

  name      = "argocd-root"
  namespace = "argocd"

  repository = "https://argoproj.github.io/argo-helm"
  chart      = "argocd-apps"
  version    = "2.0.9"

  values = [yamlencode({
    applications = {
      platform = {
        namespace  = "argocd"
        project    = "default"
        finalizers = ["resources-finalizer.argocd.argoproj.io"]
        source = {
          repoURL        = var.gitops_repo_url
          targetRevision = var.gitops_revision
          path           = "gitops/platform"
          helm = {
            valuesObject = local.gitops_bridge_values
          }
        }
        destination = {
          server    = "https://kubernetes.default.svc"
          namespace = "argocd"
        }
        syncPolicy = {
          automated = { prune = true, selfHeal = true }
          retry = {
            limit   = 10
            backoff = { duration = "15s", factor = 2, maxDuration = "5m" }
          }
        }
      }
    }
  })]

  depends_on = [helm_release.argocd]
}
