# GitLab REST calls

Base `https://gitlab.com/api/v4`, or the same path below the address of a server of one's own. Header: `PRIVATE-TOKEN: <token>`, a
personal, project or group access token with the scope `api`. Its owner needs a role in the project that may write issues, labels and
links, probably Reporter. Paths below start with `/projects/{project}`, except `GET /user`.

`{project}` is the whole path as **one** escaped part, also for groups inside groups: `group/subgroup/project` becomes
`group%2Fsubgroup%2Fproject`.

| Call | Body or note |
|---|---|
| `GET /user` | the owner of the token, with `id` and `username`. The whole path, without the start above |
| `GET` without more | the project, with `id` and `visibility`: `public`, `internal` (everybody with an account on the server) or `private`. 404 also for a project that the token may not see |
| `GET /issues?scope=all&state=all&order_by=created_at&sort=asc&per_page=100&page=N` | open and closed issues, the oldest first. The header `X-Next-Page` is empty on the last page |
| `GET /issues/{iid}` | one issue |
| `POST /issues` | `{title, description, labels}`, `labels` separated by commas; answers 201 with `iid`. A title has at most 255 characters, a description 1,048,576 |
| `PUT /issues/{iid}` | `{title, description, state_event}`; `state_event` is `close` or `reopen`, and Ideamill never sends it |
| `POST /labels` | `{name, color, description}`, `color` with `#`. 409 when the project has it already, 400 with `already exists` when a group above it has it |
| `GET /issues/{iid}/links` | the linked issues, also those of other projects: compare `project_id`. Without pages |
| `POST /issues/{iid}/links` | `{target_project_id, target_issue_iid, link_type}`; `target_project_id` can be the path, not escaped in JSON. 409 when the two are linked already |

- Calls address an issue by **`iid`**, the number that people see. `id` is another number, for the whole server, and is not used here.
- `state` is `opened` or `closed`. `description` can be `null`. An issue names its author in `author`, with `id` and `username`.
- `link_type` is always `relates_to`. `blocks` and `is_blocked_by` need a paid plan, and so do real epics. `relates_to` has no direction and
  is shown at both issues, so the text of a ticket says what it waits for.
- A line in a description that begins with `/` can be a quick action, such as `/close`. `@name`, `#1`, `!1`, `&1`, `~label`, `%milestone`,
  `$1`, `GL-1`, `[issue:1]` and the address of an issue become mentions or references.
- `429` with `Retry-After` or `RateLimit-Reset`: wait as told, one minute at most, then give up with a clear error.
- An error is in `message`, as a text or as lists of texts by the name of a field, or in `error` and `error_description`.

## Not tried on a real server

This page and the client were written from memory, without a network. **None of these calls was tried on a real server**, neither on
GitLab.com nor on a server of one's own. The tests use a stand-in that was written from this page, so they cannot show where the page
is wrong. Not tried are:

- `GET /user`
- `GET /projects/{project}`, also with groups inside groups
- `GET /projects/{project}/issues` and its pages
- `GET /projects/{project}/issues/{iid}`
- `POST /projects/{project}/issues`
- `PUT /projects/{project}/issues/{iid}`
- `POST /projects/{project}/labels`, and the answers for a label that is there already
- `GET /projects/{project}/issues/{iid}/links`
- `POST /projects/{project}/issues/{iid}/links`, and the answer for a link that is there already

Look at these too when you try it: the role that the token needs, whether GitLab stores a title and a description exactly as they were
sent (if not, Ideamill takes the issue for one that a person edited), whether a zero-width space keeps every mention, reference and
quick action from working, the limits of calls, a private certificate, and a server below a path such as `https://example.org/gitlab`.
