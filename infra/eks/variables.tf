variable "admin_principal_arns" {
  description = "Extra IAM user/role ARNs given cluster-admin via EKS access entries (the identity running Terraform is always admin)"
  type        = list(string)
  default     = []
}

variable "api_allowed_cidrs" {
  description = "CIDRs allowed to reach the public EKS API endpoint. Set to your own IP (x.x.x.x/32)."
  type        = list(string)

  validation {
    condition     = length(var.api_allowed_cidrs) > 0 && alltrue([for c in var.api_allowed_cidrs : can(cidrhost(c, 0))])
    error_message = "Give at least one valid CIDR, e.g. [\"203.0.113.7/32\"]."
  }
}

variable "argocd_allowed_cidrs" {
  description = "CIDRs allowed through the Argo CD ALB. Empty = same as api_allowed_cidrs."
  type        = list(string)
  default     = []
}

variable "argocd_certificate_arn" {
  description = "Optional ACM certificate ARN (same region) for HTTPS on the Argo CD ALB. Empty = HTTP only."
  type        = string
  default     = ""
}

variable "cluster_name" {
  description = "EKS cluster name (also used as a prefix for related resources)"
  type        = string
  default     = "devboard"
}

variable "db_deletion_protection" {
  description = "Block deletion of the prod RDS instance. Keep false while you tear the stack down daily."
  type        = bool
  default     = false
}

variable "db_instance_class" {
  description = "RDS instance class for the prod database"
  type        = string
  default     = "db.t4g.micro"
}

variable "enable_argocd" {
  description = "Install Argo CD and the root app-of-apps (gitops/platform)"
  type        = bool
  default     = true
}

variable "enable_nat_gateway" {
  description = "true: nodes in private subnets behind one NAT gateway (~$40/mo). false: nodes in public subnets with public IPs (no NAT cost, less isolation)."
  type        = bool
  default     = true
}

variable "enable_rds" {
  description = "Create the prod RDS PostgreSQL instance"
  type        = bool
  default     = true
}

variable "github_repository" {
  description = "owner/name of the GitHub repo whose main-branch workflows may push to ECR"
  type        = string
  default     = "onkarghugare08/devboard-starter"
}

variable "gitops_repo_url" {
  description = "Git repo Argo CD syncs from (public HTTPS, no credentials needed)"
  type        = string
  default     = "https://github.com/onkarghugare08/devboard-starter.git"
}

variable "gitops_revision" {
  description = "Branch/tag Argo CD tracks. Use a phase branch to test before merging to main."
  type        = string
  default     = "main"
}

variable "kubernetes_version" {
  description = "EKS Kubernetes minor version"
  type        = string
  default     = "1.36"
}

variable "node_capacity_type" {
  description = "SPOT (~70% cheaper, can be interrupted) or ON_DEMAND"
  type        = string
  default     = "SPOT"

  validation {
    condition     = contains(["SPOT", "ON_DEMAND"], var.node_capacity_type)
    error_message = "node_capacity_type must be SPOT or ON_DEMAND."
  }
}

variable "node_instance_types" {
  description = "Instance types for the node group. Several similar 8 GiB types make Spot capacity more reliable (Ollama needs ~2-3 GiB)."
  type        = list(string)
  default     = ["t3.large", "t3a.large", "m5.large", "m6i.large"]
}

variable "node_size" {
  description = "Node group size. Cluster Autoscaler moves between min and max."
  type = object({
    min     = number
    max     = number
    desired = number
  })
  default = {
    min     = 2
    max     = 4
    desired = 2
  }

  validation {
    condition     = var.node_size.min <= var.node_size.desired && var.node_size.desired <= var.node_size.max
    error_message = "Need min <= desired <= max."
  }
}

variable "region" {
  description = "AWS region"
  type        = string
  default     = "ap-south-1"
}

variable "vpc_cidr" {
  description = "CIDR block for the VPC"
  type        = string
  default     = "10.20.0.0/16"
}
