{{/* Sync policy shared by every platform Application. */}}
{{- define "platform.syncPolicy" -}}
syncPolicy:
  automated:
    prune: true
    selfHeal: true
  syncOptions:
    - CreateNamespace=true
    - ServerSideApply=true
  retry:
    limit: 10
    backoff:
      duration: 15s
      factor: 2
      maxDuration: 5m
{{- end }}

{{/*
Annotations shared by every Ingress on the admin ALB (Argo CD, Grafana). They
join one IngressGroup, so the AWS LB Controller builds a single ALB for both,
with one rule per Ingress. Group-wide settings (name, CIDRs, ports, cert) must
match on every member, which is why they live here.
*/}}
{{- define "platform.adminAlbAnnotations" -}}
alb.ingress.kubernetes.io/group.name: {{ printf "%s-admin" .Values.cluster.name }}
alb.ingress.kubernetes.io/load-balancer-name: {{ printf "%s-admin" .Values.cluster.name | trunc 32 }}
alb.ingress.kubernetes.io/scheme: internet-facing
alb.ingress.kubernetes.io/target-type: ip
alb.ingress.kubernetes.io/backend-protocol: HTTP
alb.ingress.kubernetes.io/inbound-cidrs: {{ join "," .Values.argocd.allowedCidrs | quote }}
alb.ingress.kubernetes.io/tags: Project=devboard
{{- if .Values.argocd.certificateArn }}
alb.ingress.kubernetes.io/certificate-arn: {{ .Values.argocd.certificateArn | quote }}
alb.ingress.kubernetes.io/listen-ports: '[{"HTTP": 80}, {"HTTPS": 443}]'
alb.ingress.kubernetes.io/ssl-redirect: "443"
alb.ingress.kubernetes.io/ssl-policy: ELBSecurityPolicy-TLS13-1-2-2021-06
{{- else }}
alb.ingress.kubernetes.io/listen-ports: '[{"HTTP": 80}]'
{{- end }}
{{- end }}
