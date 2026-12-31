# GitHub REST calls

Base `https://api.github.com`. Headers: `Authorization: Bearer <token>`, `Accept: application/vnd.github+json`, `X-GitHub-Api-Version: 2026-03-10`.
A classic token with `repo`, or `public_repo` for public repos. Paths below start with `/repos/{owner}/{repo}`.

| Call | Body or note |
|---|---|
| `GET /issues?state=all&per_page=100&page=N` | also returns pull requests: skip items with the field `pull_request` |
| `POST /issues` | `{title, body, labels}`; answers 201 with `number` and `id` |
| `PATCH /issues/{number}` | `{title, body, state}` |
| `POST /issues/{number}/labels` | `{labels: [...]}` adds |
| `POST /labels` | `{name, color, description}`; 422 when it is there already. A name has at most 50 characters |
| `POST /issues/{number}/sub_issues` | `{sub_issue_id}` |
| `GET /issues/{number}/sub_issues` | list |
| `POST /issues/{number}/dependencies/blocked_by` | `{issue_id}`: the issue that must be done first |
| `GET /issues/{number}/dependencies/blocked_by` | list |
| `GET /issues/{number}/timeline?per_page=100` | events, such as `cross-referenced` with the pull request in `source.issue` |
| `GET /contents/{path}` | with `Accept: application/vnd.github.raw+json` the file itself |
| `GET /git/trees/{branch}?recursive=1` | all paths; `truncated: true` when there are too many |

- `sub_issue_id` and `issue_id` are the field **`id`** of an issue, not its `number`.
- Follow pages until one has fewer than 100 items.
- `403` or `429` with `Retry-After` or `X-RateLimit-Remaining: 0`: wait as told, one minute at most, then give up with a clear error.
- Wait a second between two calls that create something. GitHub limits bursts.
