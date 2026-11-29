#!/usr/bin/env bash
set -Eeuo pipefail
[[ ${RELEASE_SHA:-} =~ ^[0-9a-f]{40}$ && ${CI_RUN_ID:-} =~ ^[0-9]+$ ]] || {
    printf 'A complete main SHA and numeric CI run ID are required.\n' >&2; exit 2;
}
repository=${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}
current=$(gh api "repos/$repository/git/ref/heads/main" --jq '.object.sha')
[[ $RELEASE_SHA == "$current" ]] || { printf 'Release must be the current main revision.\n' >&2; exit 2; }
gh api "repos/$repository/actions/runs/$CI_RUN_ID" | jq --exit-status \
    --arg sha "$RELEASE_SHA" --arg repository "$repository" '
    .head_sha == $sha and .head_branch == "main" and
    .head_repository.full_name == $repository and .name == "CI" and
    .status == "completed" and .conclusion == "success" and
    (.event == "push" or .event == "workflow_dispatch") and
    ((.path | split("@")[0]) == ".github/workflows/ci.yml")
' >/dev/null
printf 'Verified CI %s for %s\n' "$CI_RUN_ID" "$RELEASE_SHA"
