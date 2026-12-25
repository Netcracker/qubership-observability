#!/usr/bin/env bash
# Moves unfinished issues from completed sprints to the current sprint of a GitHub project.
#
# An issue moves when all of these hold:
#   - it is open;
#   - its project Status is not ROLLOVER_DONE_STATUS;
#   - its Iteration is a completed sprint;
#   - its repository has the ROLLOVER_TOPIC topic.
#
# Environment:
#   GH_TOKEN              token that can read the repositories and edit the organization project
#   ROLLOVER_OWNER        organization that owns the project (default: Netcracker)
#   ROLLOVER_PROJECT      project number (default: 10)
#   ROLLOVER_TOPIC        repository topic (default: qubership-observability)
#   ROLLOVER_FIELD        name of the iteration field (default: Iteration)
#   ROLLOVER_DONE_STATUS  Status value of finished work (default: Done)
#   ROLLOVER_DRY_RUN      "true" lists the issues without moving them (default: false)
#
# Run locally: ROLLOVER_DRY_RUN=true tools/sprint-rollover/rollover.sh

set -euo pipefail

owner=${ROLLOVER_OWNER:-Netcracker}
project=${ROLLOVER_PROJECT:-10}
topic=${ROLLOVER_TOPIC:-qubership-observability}
field=${ROLLOVER_FIELD:-Iteration}
done_status=${ROLLOVER_DONE_STATUS:-Done}
dry_run=${ROLLOVER_DRY_RUN:-false}

summary() {
    echo "$1"
    if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
        echo "$1" >>"$GITHUB_STEP_SUMMARY"
    fi
}

# shellcheck disable=SC2016 # GraphQL variables, not shell expansions.
project_query='
query($owner: String!, $project: Int!, $field: String!) {
    organization(login: $owner) {
        projectV2(number: $project) {
            id
            field(name: $field) {
                ... on ProjectV2IterationField {
                    id
                    configuration {
                        iterations { id title startDate duration }
                        completedIterations { id }
                    }
                }
            }
        }
    }
}'

# shellcheck disable=SC2016 # GraphQL variables, not shell expansions.
items_query='
query($projectId: ID!, $field: String!, $endCursor: String) {
    node(id: $projectId) {
        ... on ProjectV2 {
            items(first: 100, after: $endCursor) {
                pageInfo { hasNextPage endCursor }
                nodes {
                    id
                    iteration: fieldValueByName(name: $field) {
                        ... on ProjectV2ItemFieldIterationValue { iterationId title }
                    }
                    status: fieldValueByName(name: "Status") {
                        ... on ProjectV2ItemFieldSingleSelectValue { name }
                    }
                    content {
                        __typename
                        ... on Issue { number title state url repository { nameWithOwner } }
                    }
                }
            }
        }
    }
}'

project_json=$(gh api graphql -f query="$project_query" -f owner="$owner" -F project="$project" -f field="$field")
project_id=$(jq -r '.data.organization.projectV2.id' <<<"$project_json")
field_id=$(jq -r '.data.organization.projectV2.field.id // empty' <<<"$project_json")
if [[ -z "$field_id" ]]; then
    echo "::error::Project $owner/$project has no iteration field named '$field'."
    exit 1
fi

# The current sprint is the upcoming iteration whose date range contains today.
current=$(jq -c '
    .data.organization.projectV2.field.configuration.iterations[]
    | ((.startDate + "T00:00:00Z") | fromdateiso8601) as $start
    | select($start <= now and now < $start + .duration * 86400)
' <<<"$project_json" | head -n 1)
if [[ -z "$current" ]]; then
    summary "No sprint covers today, so there is nothing to move into."
    exit 0
fi
current_id=$(jq -r '.id' <<<"$current")
current_title=$(jq -r '.title' <<<"$current")
completed_ids=$(jq -c '[.data.organization.projectV2.field.configuration.completedIterations[].id]' <<<"$project_json")

repos=$(gh search repos --owner "$owner" --topic "$topic" --limit 1000 --json fullName --jq '[.[].fullName]')

stale=$(
    gh api graphql --paginate -f query="$items_query" -f projectId="$project_id" -f field="$field" \
        --jq '.data.node.items.nodes[]' |
        jq -c --argjson completed "$completed_ids" --argjson repos "$repos" --arg done_status "$done_status" '
            select(.content.__typename == "Issue" and .content.state == "OPEN")
            | select((.status.name // "") != $done_status)
            | select(.iteration.iterationId as $id | $id != null and ($completed | index($id)) != null)
            | select(.content.repository.nameWithOwner as $repo | ($repos | index($repo)) != null)
        '
)

if [[ -z "$stale" ]]; then
    summary "No unfinished issues in completed sprints. Current sprint: $current_title."
    exit 0
fi

count=$(wc -l <<<"$stale")
if [[ "$dry_run" == "true" ]]; then
    summary "Dry run: $count issue(s) would move to $current_title."
else
    summary "Moving $count issue(s) to $current_title."
fi
summary ""

failed=0
while IFS= read -r item; do
    item_id=$(jq -r '.id' <<<"$item")
    line=$(jq -r '"- \(.content.url) (from \(.iteration.title), \(.status.name // "no status")): \(.content.title)"' <<<"$item")
    if [[ "$dry_run" == "true" ]]; then
        summary "$line"
        continue
    fi
    # The Projects API returns occasional 502 errors, so each edit gets three attempts.
    for attempt in 1 2 3; do
        if gh project item-edit --project-id "$project_id" --id "$item_id" \
            --field-id "$field_id" --iteration-id "$current_id" >/dev/null; then
            summary "$line"
            break
        fi
        if [[ $attempt -eq 3 ]]; then
            summary "$line (failed to move)"
            failed=$((failed + 1))
        else
            sleep $((attempt * 5))
        fi
    done
done <<<"$stale"

if [[ $failed -gt 0 ]]; then
    echo "::error::$failed issue(s) failed to move to $current_title. Rerun the workflow to retry them."
    exit 1
fi
