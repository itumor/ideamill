# Jira REST calls

`GET /rest/api/2/serverInfo` below the address of the server says in `deploymentType` what it is: `Cloud`, or anything else for Data
Center. Cloud gets version 3 of the API and Data Center version 2, so paths below start with `/rest/api/3` or `/rest/api/2`.

`IDEAMILL_JIRA_TOKEN` holds what Jira accepts:

| Server | Value | Header |
|---|---|---|
| Cloud | `email:token`, with an API token of that account | `Authorization: Basic <base64 of email:token>` |
| Data Center, from 8.14 | a personal access token, which has no colon | `Authorization: Bearer <token>` |

The colon alone decides which header is sent. The account needs the right to see the project and to create, edit and link issues in it.

| Call | Body or note |
|---|---|
| `GET /myself` | the owner of the token: `accountId` in Cloud, `key` and `name` on Data Center |
| `GET /project/{KEY}` | the project with its `key`. 404 also for one that the token may not see. Asked again without the token: only if that shows the project too, everybody can read it |
| `GET /issue/createmeta/{KEY}/issuetypes?startAt=N&maxResults=50` | the types of issues, with `id`, `name`, `subtask`, and in Cloud `hierarchyLevel`, which is 1 for epics. The list is called `issueTypes` in Cloud and `values` on Data Center |
| `GET /issue/createmeta/{KEY}/issuetypes/{id}?startAt=N&maxResults=50` | the fields of a type, with `fieldId`, `name`, `required`, `hasDefaultValue` and `schema.custom`. The list is called `fields` or `values` |
| `GET /search/jql?jql=...&fields=...&properties=ideamill&nextPageToken=...` | Cloud: a page of issues; without `nextPageToken` it is the last one |
| `GET /search?jql=...&fields=...&startAt=N` | Data Center: a page of issues, with `total` |
| `GET /issue/{KEY-1}?fields=...&properties=ideamill` | one issue. A moved issue comes back with its new key |
| `POST /issue` | `{fields, properties}`; answers with `id` and `key`. `fields` has `project`, `issuetype`, `summary`, `description` and `labels` |
| `PUT /issue/{KEY-1}` | `{fields, properties}`; answers 204 without a body |
| `POST /issueLink` | `{type, inwardIssue, outwardIssue}`; answers 201 without a body |

- **Direction of a link.** `{"type": {"name": "Blocks"}, "inwardIssue": {"key": "SHOP-1"}, "outwardIssue": {"key": "SHOP-2"}}` means that
  SHOP-1 blocks SHOP-2: the blocker is the `inwardIssue` and the ticket that waits is the `outwardIssue`. When SHOP-2 is read, its field
  `issuelinks` has an entry with the `inwardIssue` SHOP-1, and that of SHOP-1 has one with the `outwardIssue` SHOP-2.
- **Epics.** In Cloud a ticket names its epic in the field `parent`, as `{"key": "SHOP-1"}`. On Data Center it is the field whose
  `schema.custom` ends with `gh-epic-link`, with the key as a text, and an epic also needs a name in the field with `gh-epic-label`. The
  ids of these fields differ on each server. JQL finds the tickets with `parent = SHOP-1` or `cf[10014] = SHOP-1`.
- **Fields.** Ideamill fills project, type, summary, description, labels and the name of an epic. Jira fills the reporter and every field
  with `hasDefaultValue`. Any other field with `required` stops Ideamill before the first write.
- **Text.** `description` is a document in the Atlassian Document Format in Cloud, and wiki markup on Data Center. A summary has at most
  255 characters, a description 32,767. A backslash in wiki markup makes the next sign plain text; two of them break the line, so
  a real backslash is written `&#92;`.
- **Properties.** `properties` in a write is a list of `{key, value}`, and in an answer an object by key. People do not see them. Ideamill
  uses only `ideamill`: `{mark, text, sent}`, which are the key in the plan, the SHA-256 of the text of the plan and that of the text that was sent.
- **The search can lag** behind the writes. Ideamill therefore reads the next numbers after the last found one until three in a row have no issue.
- `statusCategory.key` of `status` is `done` for a closed issue. Ideamill never changes a status. `creator` is who made the issue, and cannot be changed.
- `429` with `Retry-After`: wait as told, one minute at most, then give up with a clear error.
- An error is in `errorMessages`, a list of texts, and in `errors`, texts by the id of a field.

## Not tried on a real server

This page and the client were written from memory, without a network. **None of these calls was tried on a real server**, neither in Jira
Cloud nor on Data Center. The tests use a stand-in that was written from this page, so they cannot show where the page is wrong. That
goes for every call in the table, and for the call of `serverInfo`.

Look at these too when you try it: the direction of `Blocks`; whether `properties` are accepted by `POST` and `PUT` in the same call on both
kinds of server, because without them a lost answer creates a double; whether Jira returns a description so that Ideamill does not take
it for one that a person edited; whether `GET /search` on Data Center returns `properties` (if not, Ideamill reads its own issues one by
one, which it finds by their labels); whether the reporter is filled when `createmeta` calls it required; the escapes in wiki markup;
a project whose epics have another name than `Epic` on Data Center; the limits of calls; a private certificate; and a server below a
path such as `https://example.org/jira`.
