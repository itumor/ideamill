# Claude Code as a model

Recorded with Claude Code on 2026-12-31. The prompt goes through standard input, never into the arguments: other users of the machine can read those.

```bash
claude -p --output-format json --json-schema "$SCHEMA" --system-prompt "$RULES" --model "$MODEL" \
  --tools "" --setting-sources "" --strict-mcp-config --no-session-persistence < prompt.txt
```

`--tools ""` leaves the model without tools, so text of a person cannot make it read files or run commands.

`--setting-sources ""` keeps the settings of the person out of the question. The empty value is an argument of its own.

- With `user` instead, their private `CLAUDE.md`, the start texts of their plugins and their default model reach every question. The same small
  question had 9315 tokens of input with `user` and 1352 with the empty value (tried on 2027-01-01).
- A default model in these settings does not count any more. Without `--model` the default of the account answers; `--model` chooses another one.
- The login of `claude` on the machine still works. A login that is made only in the settings, such as `apiKeyHelper`, is not seen. For that
  there are the providers `anthropic` and `openai`, see [Models](../architecture.md#models).

In Go this is `WithoutSettings` of `llm.Claude`. The server and every command that asks a model set it; without it the value is `user`.

Start it in an empty temporary folder. Standard output is one JSON object. The fields that matter:

```json
{
  "type": "result",
  "subtype": "success",
  "is_error": false,
  "result": "{\"say\":\"Lunch menu page. One question:\",\"questions\":[\"Who updates the menu each day?\"]}",
  "structured_output": { "say": "Lunch menu page. One question:", "questions": ["Who updates the menu each day?"] },
  "modelUsage": { "claude-opus-5-6": {} },
  "total_cost_usd": 0.0393079,
  "num_turns": 2
}
```

Use `structured_output`. An exit code other than 0, `is_error: true`, or a missing `structured_output` is an error.
`modelUsage` has the name of each model that answered as a key; its values are left out here. Ideamill logs the names, such as
`The model claude-opus-5-6 answers.`, after the first answer and when they change. An answer without `modelUsage` is fine and logs nothing.
There are many more fields; ignore them.
