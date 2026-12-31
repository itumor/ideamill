# GitHub REST calls

Base `https://api.github.com`. Headers: `Authorization: Bearer <token>`, `Accept: application/vnd.github+json`, `X-GitHub-Api-Version: 2026-03-10`.
A classic token with `repo`, or `public_repo` for public repos. Paths below start with `/repos/{owner}/{repo}`, except those that start with `/user` or `/orgs`.

| Call | Body or note |
|---|---|
| `GET` without more | the repo, with `default_branch` and `private`; `private: false` means that everybody can read it. 404 also for a private repo that the caller may not see |
| `POST /user/repos` | `{name, description, private, auto_init, license_template}`; creates a repo of the owner of the token and answers 201 with the repo: `id`, `full_name`, `description`, `default_branch`, `private`. `auto_init: true` makes a first commit with a README, and with the licence if `license_template` has its key, such as `mit`. 422 with `name already exists on this account` when the name is taken. The whole path |
| `POST /orgs/{org}/repos` | the same for an organisation. The whole path |
| `GET /languages` | `{"Go": 1234}`: bytes for each language, `{}` for an empty repo |
| `GET /user` | the owner of the token, with `id` and `login`. The whole path, without the start above |
| `GET /issues?state=all&per_page=100&page=N` | also returns pull requests: skip items with the field `pull_request`. `state=open` gives only the open ones, the newest first. 410 when issues are turned off. A pull request has `state`, `closed_at` and `pull_request.merged_at`, and its `id` is the one of `source.issue` in a timeline |
| `POST /issues` | `{title, body, labels}`; answers 201 with `number` and `id` |
| `PATCH /issues/{number}` | `{title, body, state}` |
| `POST /issues/{number}/labels` | `{labels: [...]}` adds |
| `POST /labels` | `{name, color, description}`; 422 when it is there already. A name has at most 50 characters |
| `POST /issues/{number}/sub_issues` | `{sub_issue_id}` |
| `GET /issues/{number}/sub_issues` | list |
| `POST /issues/{number}/dependencies/blocked_by` | `{issue_id}`: the issue that must be done first |
| `GET /issues/{number}/dependencies/blocked_by` | list |
| `GET /issues/{number}/timeline?per_page=100` | events, the oldest first, each with `event`, `created_at` and `actor`: `cross-referenced` with the pull request in `source.issue`, which can be of another repo and can only mention the issue; `labeled` and `unlabeled` with `label.name`; `closed`; `reopened`; `commented` with `body`. An account has `type`, `Bot` for an app |
| `GET /contents/{path}` | with `Accept: application/vnd.github.raw+json` the file itself, of the default branch |
| `GET /contents/{path}?ref={sha}` | the same file as it is in that commit |
| `GET /git/trees/{branch}?recursive=1` | all paths; instead of the branch also the SHA of a tree, such as `tree.sha` of a commit; `truncated: true` when there are too many. `mode` is `120000` for a symlink. Without `recursive` only the top folder. 409 when the repo has no commit |
| `GET /git/ref/heads/{branch}` | `{ref, object: {sha}}`, the newest commit of a branch. 404 without the branch, 409 when the repo has no commit |
| `GET /git/commits/{sha}` | `{sha, tree: {sha}, parents}`; `parents` is empty for the first commit of a repo |
| `POST /git/trees` | `{base_tree, tree: [{path, mode: "100644", type: "blob", content}]}`; answers 201 with `sha`. All other files of `base_tree` stay; without it they would be gone |
| `POST /git/commits` | `{message, tree, parents: [sha]}`; answers 201 with `sha`. No branch changes |
| `POST /git/refs` | `{ref: "refs/heads/{branch}", sha}` creates a branch; 422 when it is there already |
| `PATCH /git/refs/heads/{branch}` | `{sha, force}` moves a branch. `force: true` also drops commits that are not below `sha`; with `force: false` GitHub refuses such a move with 422 |
| `GET /pulls?state=open&head={owner}:{branch}&per_page=100&page=N` | pull requests from that branch; also from a fork of the same owner, so compare `head.repo.full_name` |
| `GET /pulls/{number}` | `number`, `state` (a merged one is `closed`), `title`, `body`, `head` with `ref` and `repo`, which is `null` when the fork is gone |
| `POST /pulls` | `{title, head, base, body}`; answers 201 with `number`. 422 when an open one from `head` to `base` is there |
| `PATCH /pulls/{number}` | `{title, body}` |

- A token with fine-grained rights needs "Contents" and "Pull requests", both with write access, for the calls below `/git` and `/pulls`.
- **New repo:** `POST /user/repos`, `POST /orgs/{org}/repos` and `PATCH /git/refs/heads/{branch}` with `force: false` were not tried on the real service yet,
  and neither was the first commit after `auto_init`. They were written without a sample of a real answer and tested with `httptest` only.
- A classic token needs `repo` to create a private repo, and `public_repo` or `repo` for a public one. One with fine-grained rights needs
  "Administration" and "Contents", both with write access.
- `sub_issue_id` and `issue_id` are the field **`id`** of an issue, not its `number`.
- An issue names its author in `user`, with `id` and `login`. Compare the `id`, because a login can change. An account that is gone can be `null`.
- An issue has at most one parent. Adding it as a sub-issue to a second one is refused.
- `GET /issues/{number}` reads one issue. For an issue that was moved to another repo, the answer can be a redirect to it. One that was deleted is 410 or 404.
- Reading a public repo works without `Authorization`, but only 60 calls in an hour.
- Follow pages until one has fewer than 100 items.
- `403` or `429` with `Retry-After` or `X-RateLimit-Remaining: 0`: wait as told, one minute at most, then give up with a clear error.
- Wait a second between two calls that create something. GitHub limits bursts.
