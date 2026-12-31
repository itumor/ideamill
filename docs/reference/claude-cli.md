# Claude Code as a model

Recorded with Claude Code on 2026-12-31. The prompt goes through standard input, never into the arguments: other users of the machine can read those.

```bash
claude -p --output-format json --json-schema "$SCHEMA" --system-prompt "$RULES" --model "$MODEL" \
  --tools "" --setting-sources user --strict-mcp-config --no-session-persistence < prompt.txt
```

`--tools ""` leaves the model without tools, so text of a person cannot make it read files or run commands.
Start it in an empty temporary folder. Standard output is one JSON object. The fields that matter:

```json
{
  "type": "result",
  "subtype": "success",
  "is_error": false,
  "result": "{\"say\":\"Lunch menu page. One question:\",\"questions\":[\"Who updates the menu each day?\"]}",
  "structured_output": { "say": "Lunch menu page. One question:", "questions": ["Who updates the menu each day?"] },
  "total_cost_usd": 0.0393079,
  "num_turns": 2
}
```

Use `structured_output`. An exit code other than 0, `is_error: true`, or a missing `structured_output` is an error.
There are many more fields; ignore them.
