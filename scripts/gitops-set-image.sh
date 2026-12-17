#!/usr/bin/env bash
# Set the backend and frontend images in one environment's values file.
#
#   scripts/gitops-set-image.sh deploy/envs/dev/values.yaml \
#       onkar1817/devboard-backend:abc1234 onkar1817/devboard-frontend:abc1234
#
# Needs mikefarah/yq v4 (preinstalled on GitHub's ubuntu runners).
set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "usage: $0 <values.yaml> <backend-image:tag> <frontend-image:tag>" >&2
  exit 2
fi

file="$1" backend="$2" frontend="$3"

# repo[/path]:tag. No "latest" and no empty tag, because every env must be pinned.
ref_re='^[a-z0-9.-]+(:[0-9]+)?(/[a-z0-9._-]+)+:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$'
for img in "$backend" "$frontend"; do
  if ! [[ "$img" =~ $ref_re ]] || [[ "$img" == *:latest ]]; then
    echo "refusing to write image ref '$img' (want lowercase repo/name:tag; :latest is not allowed)" >&2
    exit 1
  fi
done

[ -f "$file" ] || { echo "no such file: $file" >&2; exit 1; }

BACKEND="$backend" FRONTEND="$frontend" \
  yq -i '.backend.image = strenv(BACKEND) | .frontend.image = strenv(FRONTEND)' "$file"

echo "$file:"
yq '.backend.image, .frontend.image' "$file" | sed 's/^/  /'
