terraform {
  required_version = ">= 1.14"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
    helm = {
      source  = "hashicorp/helm"
      version = "~> 3.3"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.9"
    }
  }

  # Partial config: values come from backend.hcl (see backend.hcl.example),
  # produced by the bootstrap stack. `terraform init -backend-config=backend.hcl`
  backend "s3" {}
}
