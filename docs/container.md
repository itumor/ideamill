# Start with Docker Compose

`compose.yaml` starts Ideamill and a [whisper.cpp server](reference/whisper.md) for speech. The first start builds both images and
downloads the speech model.

The container has no Claude Code, so it needs a key or a local model.

With a key of Anthropic:

```bash
export ANTHROPIC_API_KEY=...            # your key
export IDEAMILL_MODEL=...               # the name of a model
export IDEAMILL_GITHUB_TOKEN=...        # to publish tickets and to read private repos
export IDEAMILL_GITLAB_TOKEN=...        # only to publish to GitLab
export IDEAMILL_JIRA_TOKEN=...          # only to publish to Jira: email:token for Cloud, a personal access token for Data Center
export IDEAMILL_JIRA_URL=...            # only to publish to Jira: its address, such as https://example.atlassian.net
docker compose up
```

`IDEAMILL_REVIEW_MODEL` can name another model of the same provider that reviews each specification. Without it the same model does that.

With a local model such as Ollama, and without `OPENAI_API_KEY`, because a key is not sent over plain `http` to another host:

```bash
export IDEAMILL_LLM=openai
export IDEAMILL_LLM_URL=http://host.docker.internal:11434/v1
export IDEAMILL_MODEL=...               # a model that is loaded there
docker compose up
```

`localhost` inside the container is the container itself; `host.docker.internal` is your machine. On Linux the model server must also
listen on the address of the Docker bridge, not only on `127.0.0.1`. The page then names `host.docker.internal` as the place that gets
your words.

For a GitLab server of your own set `IDEAMILL_GITLAB_URL` to its address. If it has a private certificate, put the PEM file into the
container with a file `compose.override.yaml`, and set `IDEAMILL_GITLAB_CA=/gitlab-ca.pem`. User 65532 must be able to read it:

```yaml
services:
  ideamill:
    volumes:
      - ./gitlab-ca.pem:/gitlab-ca.pem:ro
```

A Jira server with a private certificate works the same way with `IDEAMILL_JIRA_CA`, and so does a rubric of your own for the quality of a
specification with `IDEAMILL_RUBRIC`. Its form is described in [architecture.md](architecture.md#quality-of-a-specification).

The settings can also stand in a file `.env` beside `compose.yaml`. Git and the image leave it out.

Open <http://localhost:8480>. Use `localhost`, not `127.0.0.1`: Ideamill refuses names that it does not know, and inside the container it
does not know that address.

## Use another port

If something else uses 8480, such as an Ideamill that was started without a container, choose another port with `IDEAMILL_PORT`:

```bash
IDEAMILL_PORT=8486 docker compose up
```

Then open <http://localhost:8486>, the address that Ideamill prints at the start. Inside the container it still listens on 8480.
`compose.yaml` publishes the port and also gives it to Ideamill as `IDEAMILL_OUTSIDE_PORT`. Do not change only `ports`: Ideamill refuses
a port that it does not know.

## On a computer with an ARM processor

The image of whisper.cpp exists for `linux/amd64` only, so `compose.yaml` names that platform for the speech server. Docker Desktop runs
it through emulation on ARM, such as on a Mac with an Apple chip, and speech is slower there because of that. Ideamill itself is built
for the processor of your machine.

The faster way on a Mac is `whisper-server` from Homebrew together with `ideamill serve`, both without Docker. The
[page about whisper.cpp](reference/whisper.md) shows how to start the speech server.

## Check the parts

`ideamill doctor` checks model, speech, GitHub and the data folder, but not GitLab, Jira and the rubric, and says for each what to do. It ends with 1 if one needs
something, and never shows a key. While Ideamill runs:

```bash
docker compose exec ideamill /ideamill doctor
```

If `serve` refused to start, for example without a key:

```bash
docker compose run --rm ideamill doctor
```

That is a new container with a network of its own. It cannot see the speech server, so it always reports speech as something to fix.

## Your data

Sessions are in the volume `data`. They are still there after `docker compose down` and the next `docker compose up`.
**`docker compose down -v` removes the volume and all sessions.**

## Safety

- Only this machine reaches the page: the port is published on `127.0.0.1`. The speech server has no port. It listens on `127.0.0.1` in
  the network that it shares with Ideamill.
- Both containers run without root, without capabilities and with a read-only file system. Only `/data` can be written.
- Keys are passed on from your environment. They are not in an image.
- The speech model has a fixed address and a SHA-256; a file with other content stops the build. The image of whisper.cpp has the moving
  tag `main`.

## Not tried without a network

This setup was written without a network and without Docker. On 2026-12-31 these parts were tried on a Mac with an Apple chip and
worked: the address of the speech model and its SHA-256, the existence of the tags `golang:1.26-alpine` and
`ghcr.io/ggml-org/whisper.cpp:main`, a new volume that user 65532 can write to, a session that is still there in a new container, and
building the image of Ideamill with `golang:1.27-bookworm` as its base. Try the rest before you rely on it:

- Building the image of Ideamill with the base image that the `Dockerfile` names, `golang:1.26-alpine`, and its CA certificates.
- Building the image of the speech server, and running it through emulation on ARM.
- The program `whisper-server` being in the `PATH` of that image, and its start without root and with a read-only file system.
- `docker compose up` itself: both services together, the page at <http://localhost:8480> and with another `IDEAMILL_PORT`, and speech over the shared network.
- `host.docker.internal` for a local model.
- `doctor` against the real services: Anthropic with `GET /v1/models/{model}`, which is from memory, OpenAI or Ollama with
  `GET /v1/models`, and GitHub with `GET /user`. The tests use stand-ins.
