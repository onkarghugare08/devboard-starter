resource "aws_ecr_repository" "app" {
  #checkov:skip=CKV_AWS_136:AES256 (AWS-owned key) is encrypted at rest; KMS CMK adds cost with no extra benefit here
  for_each = local.ecr_repositories

  name = each.key

  # A tag (commit SHA) can never be overwritten: what was scanned is what runs.
  image_tag_mutability = "IMMUTABLE"

  # Lets `terraform destroy` remove repos that still hold images.
  force_delete = true

  image_scanning_configuration {
    scan_on_push = true # free basic scan, on top of Trivy in CI
  }

  encryption_configuration {
    encryption_type = "AES256"
  }
}

resource "aws_ecr_lifecycle_policy" "app" {
  for_each = aws_ecr_repository.app

  repository = each.value.name

  policy = jsonencode({
    rules = [
      {
        rulePriority = 1
        description  = "Drop untagged layers after 1 day"
        selection = {
          tagStatus   = "untagged"
          countType   = "sinceImagePushed"
          countUnit   = "days"
          countNumber = 1
        }
        action = { type = "expire" }
      },
      {
        rulePriority = 2
        description  = "Keep the 15 most recent images (rollback window)"
        selection = {
          tagStatus   = "any"
          countType   = "imageCountMoreThan"
          countNumber = 15
        }
        action = { type = "expire" }
      },
    ]
  })
}
