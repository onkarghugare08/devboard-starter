output "app_namespaces" {
  description = "Namespaces the Helm chart is expected to deploy into"
  value       = local.app_namespaces
}

output "argocd_access" {
  description = "How to reach the Argo CD UI"
  value = var.enable_argocd ? join("\n", [
    "URL      : kubectl -n argocd get ingress argocd-server -o jsonpath='{.status.loadBalancer.ingress[0].hostname}'",
    "user     : admin",
    "password : kubectl -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d",
  ]) : null
}

output "app_url_command" {
  description = "Prints the public NLB hostname of the app Gateway (:80 prod, :8081 staging, :8082 dev)"
  value       = "kubectl -n envoy-gateway-system get gateway devboard -o jsonpath='{.status.addresses[0].value}'"
}

output "cluster_autoscaler_role_arn" {
  description = "Pod Identity role for kube-system/cluster-autoscaler"
  value       = module.cluster_autoscaler_pod_identity.iam_role_arn
}

output "cluster_endpoint" {
  description = "EKS API endpoint"
  value       = module.eks.cluster_endpoint
}

output "cluster_name" {
  description = "EKS cluster name"
  value       = module.eks.cluster_name
}

output "ecr_registry" {
  description = "ECR registry host. Set it as the GitHub repo variable ECR_REGISTRY so CI deploys from ECR."
  value       = split("/", aws_ecr_repository.app["devboard-backend"].repository_url)[0]
}

output "ecr_repository_urls" {
  description = "ECR repository URLs by name"
  value       = { for k, r in aws_ecr_repository.app : k => r.repository_url }
}

output "external_secrets_role_arn" {
  description = "Pod Identity role for external-secrets/external-secrets"
  value       = module.external_secrets_pod_identity.iam_role_arn
}

output "github_actions_role_arn" {
  description = "Set as GitHub repo variable AWS_ROLE_ARN (with ECR_ENABLED=true, AWS_REGION)"
  value       = aws_iam_role.github_ecr_push.arn
}

output "grafana_access" {
  description = "How to reach Grafana (same ALB as Argo CD, path /grafana)"
  value = join("\n", [
    "URL      : http://$(kubectl -n argocd get ingress argocd-server -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')/grafana/",
    "user     : admin",
    "password : aws secretsmanager get-secret-value --secret-id ${aws_secretsmanager_secret.grafana_admin.name} --query SecretString --output text --region ${var.region}",
  ])
}

output "kubeconfig_command" {
  description = "Run this to point kubectl at the cluster"
  value       = "aws eks update-kubeconfig --region ${var.region} --name ${module.eks.cluster_name}"
}

output "lb_controller_role_arn" {
  description = "Pod Identity role for kube-system/aws-load-balancer-controller"
  value       = module.aws_lb_controller_pod_identity.iam_role_arn
}

output "postgres_secret_names" {
  description = "Secrets Manager names for the dev/staging in-cluster Postgres passwords"
  value       = { for k, s in aws_secretsmanager_secret.postgres : k => s.name }
}

output "rds_endpoint" {
  description = "Prod RDS endpoint (host:port), or null when enable_rds = false"
  value       = var.enable_rds ? aws_db_instance.prod[0].endpoint : null
}

output "rds_master_secret_arn" {
  description = "Secrets Manager ARN holding the RDS master credentials (managed by RDS)"
  value       = var.enable_rds ? aws_db_instance.prod[0].master_user_secret[0].secret_arn : null
}

output "vpc_id" {
  description = "VPC ID"
  value       = module.vpc.vpc_id
}
