# GitHub REST calls

Base `https://api.github.com`. Headers: `Authorization: Bearer <token>`, `Accept: application/vnd.github+json`, `X-GitHub-Api-Version: 2026-03-10`.
A classic token with `repo`, or `public_repo` for public repos. Paths below start with `/repos/{owner}/{repo}`, except `GET /user`.

| Call | Body or note |
|---|---|
| `GET` without more | the repo, with `default_branch` and `private`; `private: false` means that everybody can read it. 404 also for a private repo that the caller may not see |
| `GET /languages` | `{"Go": 1234}`: bytes for each language, `{}` for an empty repo |
| `GET /user` | the owner of the token, with `id` and `login`. The whole path, without the start above |
| `GET /issues?state=all&per_page=100&page=N` | also returns pull requests: skip items with the field `pull_request`. `state=open` gives only the open ones, the newest first. 410 when issues are turned off |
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
| `GET /git/trees/{branch}?recursive=1` | all paths; `truncated: true` when there are too many. `mode` is `120000` for a symlink. Without `recursive` only the top folder. 409 when the repo has no commit |

- `sub_issue_id` and `issue_id` are the field **`id`** of an issue, not its `number`.
- An issue names its author in `user`, with `id` and `login`. Compare the `id`, because a login can change. An account that is gone can be `null`.
- An issue has at most one parent. Adding it as a sub-issue to a second one is refused.
- `GET /issues/{number}` reads one issue. For an issue that was moved to another repo, the answer can be a redirect to it.
- Reading a public repo works without `Authorization`, but only 60 calls in an hour.
- Follow pages until one has fewer than 100 items.
- `403` or `429` with `Retry-After` or `X-RateLimit-Remaining: 0`: wait as told, one minute at most, then give up with a clear error.
- Wait a second between two calls that create something. GitHub limits bursts.
