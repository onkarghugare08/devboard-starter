data "aws_availability_zones" "available" {
  state = "available"

  filter {
    name   = "opt-in-status"
    values = ["opt-in-not-required"]
  }
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

locals {
  # EKS needs subnets in at least two AZs. Two keeps NAT/LB costs down.
  azs = slice(data.aws_availability_zones.available.names, 0, 2)

  account_id = data.aws_caller_identity.current.account_id

  # Namespaces the Helm chart deploys into (Phase 5).
  app_namespaces = ["dev", "staging", "prod"]

  # Apps whose images CI pushes to ECR.
  ecr_repositories = toset(["devboard-backend", "devboard-frontend"])

  common_tags = {
    Project   = "devboard"
    ManagedBy = "Terraform"
    Stack     = "eks"
    Repo      = var.github_repository
  }
}
