#!/usr/bin/env bash
# Commit the given files and push to the current branch, rebasing and retrying
# if someone else pushed first. A no-op when nothing changed.
#
#   scripts/gitops-commit.sh "<message>" <file>...
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "usage: $0 <message> <file>..." >&2
  exit 2
fi

msg="$1"; shift
branch="$(git rev-parse --abbrev-ref HEAD)"
# Detached checkout (e.g. a tag or SHA): fall back to the ref the workflow ran on.
[ "$branch" != "HEAD" ] || branch="${GITHUB_REF_NAME:?detached HEAD and no GITHUB_REF_NAME}"

git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"

git add -- "$@"
if git diff --cached --quiet; then
  echo "No changes to commit."
  exit 0
fi
git commit -m "$msg"

for attempt in 1 2 3 4 5; do
  if git push origin "HEAD:$branch"; then
    echo "Pushed: $msg"
    exit 0
  fi
  echo "Push rejected (attempt $attempt), rebasing on origin/$branch..." >&2
  sleep $((attempt * 3))
  git pull --rebase origin "$branch"
done

echo "Could not push after 5 attempts." >&2
exit 1
