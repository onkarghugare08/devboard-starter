module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "21.30.2"

  name               = var.cluster_name
  kubernetes_version = var.kubernetes_version

  # Public endpoint, locked to your IP. Nodes talk to it privately.
  endpoint_public_access       = true
  endpoint_public_access_cidrs = var.api_allowed_cidrs
  endpoint_private_access      = true

  # Whoever runs `terraform apply` becomes cluster admin (access entry, no aws-auth ConfigMap).
  enable_cluster_creator_admin_permissions = true

  # Controllers get AWS access through EKS Pod Identity (pod-identity.tf),
  # so the older IRSA OIDC provider is not needed.
  enable_irsa = false

  access_entries = {
    for i, arn in var.admin_principal_arns : "admin-${i}" => {
      principal_arn = arn
      policy_associations = {
        admin = {
          policy_arn = "arn:${data.aws_partition.current.partition}:eks::aws:cluster-access-policy/AmazonEKSClusterAdminPolicy"
          access_scope = {
            type = "cluster"
          }
        }
      }
    }
  }

  # Audit log only, 7 days: enough to answer "who did what", cheap on CloudWatch.
  enabled_log_types                      = ["audit"]
  cloudwatch_log_group_retention_in_days = 7

  vpc_id                   = module.vpc.vpc_id
  subnet_ids               = var.enable_nat_gateway ? module.vpc.private_subnets : module.vpc.public_subnets
  control_plane_subnet_ids = module.vpc.private_subnets

  addons = {
    vpc-cni = {
      before_compute = true
      # Enforce Kubernetes NetworkPolicies (devboard-chart networkpolicy.yaml,
      # Ollama). Without this they are accepted but ignored.
      configuration_values = jsonencode({
        enableNetworkPolicy = "true"
      })
    }
    eks-pod-identity-agent = {
      before_compute = true
    }
    kube-proxy = {}
    coredns    = {}

    # Persistent volumes for the in-cluster Postgres (dev/staging) and Ollama models.
    aws-ebs-csi-driver = {
      pod_identity_association = [{
        role_arn        = module.ebs_csi_pod_identity.iam_role_arn
        service_account = "ebs-csi-controller-sa"
      }]
    }

    # Resource metrics for HPA and `kubectl top`.
    metrics-server = {}
  }

  eks_managed_node_groups = {
    default = {
      ami_type       = "AL2023_x86_64_STANDARD"
      capacity_type  = var.node_capacity_type
      instance_types = var.node_instance_types

      min_size     = var.node_size.min
      max_size     = var.node_size.max
      desired_size = var.node_size.desired

      # 40 GiB root: the Ollama image alone is ~9 GiB.
      block_device_mappings = {
        xvda = {
          device_name = "/dev/xvda"
          ebs = {
            volume_size           = 40
            volume_type           = "gp3"
            encrypted             = true
            delete_on_termination = true
          }
        }
      }

      # IMDSv2 only, and pods cannot reach node credentials (hop limit 1).
      metadata_options = {
        http_endpoint               = "enabled"
        http_tokens                 = "required"
        http_put_response_hop_limit = 1
      }

      labels = {
        "devboard/capacity" = lower(var.node_capacity_type)
      }
    }
  }
}
