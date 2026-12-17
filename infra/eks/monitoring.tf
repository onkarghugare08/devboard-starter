# Grafana admin login (gitops/platform/templates/monitoring.yaml). Generated
# here, so it is never in git and stays stable across Argo CD syncs. External
# Secrets copies it into monitoring/grafana-admin.
#
#   aws secretsmanager get-secret-value --secret-id devboard/grafana/admin \
#     --query SecretString --output text --region ap-south-1

# Shared bearer token: Alertmanager -> backend /alerts/webhook (Phase 7).
resource "random_password" "alert_webhook" {
  length  = 40
  special = false
}

resource "aws_secretsmanager_secret" "alert_webhook" {
  #checkov:skip=CKV2_AWS_57:Static shared token between two in-cluster components; rotation would need a Lambda
  #checkov:skip=CKV_AWS_149:AWS-managed key is fine here; a CMK costs $1/month each
  name                    = "devboard/alertmanager/webhook"
  description             = "Bearer token Alertmanager sends to the DevBoard backends' alert webhook"
  recovery_window_in_days = 0
}

resource "aws_secretsmanager_secret_version" "alert_webhook" {
  secret_id     = aws_secretsmanager_secret.alert_webhook.id
  secret_string = jsonencode({ token = random_password.alert_webhook.result })
}

resource "random_password" "grafana_admin" {
  length  = 24
  special = false
}

resource "aws_secretsmanager_secret" "grafana_admin" {
  #checkov:skip=CKV2_AWS_57:Rotation would need a Lambda; Grafana reads the password only at startup
  #checkov:skip=CKV_AWS_149:AWS-managed key is fine here; a CMK costs $1/month each
  name        = "devboard/grafana/admin"
  description = "Grafana admin login (kube-prometheus-stack)"

  # Immediate delete so destroy/re-apply on the same day doesn't collide.
  recovery_window_in_days = 0
}

resource "aws_secretsmanager_secret_version" "grafana_admin" {
  secret_id = aws_secretsmanager_secret.grafana_admin.id
  secret_string = jsonencode({
    username = "admin"
    password = random_password.grafana_admin.result
  })
}
