# Databases
#   prod          -> RDS PostgreSQL 16 (managed backups, encrypted, private)
#   dev / staging -> in-cluster Postgres StatefulSet (also prod when
#                    enable_rds = false); its password
#                    lives in Secrets Manager here, so nothing secret is in git.
#
# External Secrets Operator (pod-identity.tf) syncs these into k8s Secrets.

# ---------------------------------------------------------------- prod (RDS)

resource "aws_security_group" "rds" {
  count = var.enable_rds ? 1 : 0

  name        = "${var.cluster_name}-rds"
  description = "Postgres from EKS nodes/pods only"
  vpc_id      = module.vpc.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "rds_from_nodes" {
  count = var.enable_rds ? 1 : 0

  security_group_id            = aws_security_group.rds[0].id
  description                  = "Postgres from EKS nodes (VPC CNI pods use the node SG)"
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
  referenced_security_group_id = module.eks.node_security_group_id
}

resource "aws_db_parameter_group" "postgres" {
  count = var.enable_rds ? 1 : 0

  name   = "${var.cluster_name}-pg16"
  family = "postgres16"

  # Clients must use TLS (the app needs sslmode=require in prod).
  parameter {
    name         = "rds.force_ssl"
    value        = "1"
    apply_method = "pending-reboot" # static on PG16: AWS stores it this way, so match it to avoid drift
  }

  parameter {
    name  = "log_min_duration_statement"
    value = "500" # log queries slower than 500 ms
  }
}

# Created up front so the log group gets a retention (RDS would make one that never expires).
resource "aws_cloudwatch_log_group" "rds" {
  #checkov:skip=CKV_AWS_158:CloudWatch encrypts at rest by default; CMK costs extra
  #checkov:skip=CKV_AWS_338:7-day retention on purpose (cost); this is a demo DB
  count = var.enable_rds ? 1 : 0

  name              = "/aws/rds/instance/${var.cluster_name}-prod/postgresql"
  retention_in_days = 7
}

resource "aws_db_instance" "prod" {
  #checkov:skip=CKV_AWS_157:Single-AZ on purpose (cost); flip multi_az for real production
  #checkov:skip=CKV_AWS_118:Enhanced monitoring adds CloudWatch cost; Prometheus covers metrics (Phase 7)
  #checkov:skip=CKV_AWS_353:Performance Insights not needed at this scale
  #checkov:skip=CKV_AWS_293:Deletion protection is var.db_deletion_protection (off while torn down daily)
  count = var.enable_rds ? 1 : 0

  depends_on = [aws_cloudwatch_log_group.rds]

  identifier = "${var.cluster_name}-prod"

  engine                     = "postgres"
  engine_version             = "16" # latest 16.x; RDS applies minor upgrades
  auto_minor_version_upgrade = true
  instance_class             = var.db_instance_class
  parameter_group_name       = aws_db_parameter_group.postgres[0].name

  db_name  = "devboard"
  username = "devboard_admin"

  # RDS generates the password and keeps it in Secrets Manager (rotated by
  # AWS). It is never in Terraform state or in git.
  manage_master_user_password = true

  allocated_storage = 20
  storage_type      = "gp3"
  storage_encrypted = true

  db_subnet_group_name   = module.vpc.database_subnet_group_name
  vpc_security_group_ids = [aws_security_group.rds[0].id]
  publicly_accessible    = false
  multi_az               = false # single AZ to stay cheap; flip for real prod

  backup_retention_period = 1
  backup_window           = "10:00-10:30"         # UTC = 02:00-02:30 PST (us-west-2 night)
  maintenance_window      = "sun:11:00-sun:12:00" # 03:00 PST, after the backup
  copy_tags_to_snapshot   = true

  deletion_protection       = var.db_deletion_protection
  skip_final_snapshot       = !var.db_deletion_protection
  final_snapshot_identifier = var.db_deletion_protection ? "${var.cluster_name}-prod-final" : null

  performance_insights_enabled = false

  enabled_cloudwatch_logs_exports     = ["postgresql"]
  iam_database_authentication_enabled = true
}

# ----------------------------------------------------- dev / staging secrets

resource "random_password" "postgres" {
  # prod only needs one when it has no RDS (it then runs in-cluster Postgres).
  for_each = toset(concat(["dev", "staging"], var.enable_rds ? [] : ["prod"]))

  length  = 32
  special = false # avoids URL-escaping headaches in POSTGRES_URL
}

resource "aws_secretsmanager_secret" "postgres" {
  #checkov:skip=CKV2_AWS_57:Static password for a throwaway in-cluster DB; rotation would need a Lambda
  #checkov:skip=CKV_AWS_149:AWS-managed key is fine here; a CMK costs $1/month each
  for_each = random_password.postgres

  name        = "devboard/${each.key}/postgres"
  description = "Password for the in-cluster Postgres in the ${each.key} namespace"

  # Immediate delete so destroy/re-apply on the same day doesn't collide.
  recovery_window_in_days = 0
}

resource "aws_secretsmanager_secret_version" "postgres" {
  for_each = random_password.postgres

  secret_id = aws_secretsmanager_secret.postgres[each.key].id
  secret_string = jsonencode({
    username = "postgres"
    password = each.value.result
  })
}

locals {
  external_secrets_arns = concat(
    [for s in aws_secretsmanager_secret.postgres : s.arn],
    [aws_secretsmanager_secret.grafana_admin.arn, aws_secretsmanager_secret.alert_webhook.arn],
    var.enable_rds ? [aws_db_instance.prod[0].master_user_secret[0].secret_arn] : [],
  )
}
