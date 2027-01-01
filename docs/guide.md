# Guide: from nothing to tickets

This page is for somebody who never saw Ideamill. It leads from the installation to tickets on GitHub, and on to
[Proofmill](https://github.com/itumor/proofmill), which can build them.

The fastest way is [Quick start](#quick-start): one sentence, one press of a button, and the issues are there. Do you want to decide more yourself? Then go [step by step](#step-by-step).

Only want to look? `go run ./cmd/ideamill demo` in a copy of the repo needs no model, no microphone and no GitHub. Press **Step by step** there and open
the prepared idea in the list. See [step 1](#1-install) for the copy.

## Quick start

Say in one sentence what you want. Ideamill makes a plan with tickets of it without asking anything, and with one press of a button the issues.

### How to start it

1. [Install](#1-install) Ideamill, choose a [model](#3-model), and set a [GitHub token](#4-github-token). Without the token you get the plan, but no issues.
2. Start it, here with Claude Code as the model:

   ```bash
   ./ideamill serve
   ```

3. Open the address that it prints. Quick start is the first page, and you can type at once. Its own address is `#/quick`, and **Quick start** in the side bar of every other page leads to it.

### From one sentence to the issues

1. Type your idea into the field, or say it: tap or hold the microphone button. Your words then stand in the field, and you can correct them. If there is a repo already, write `owner/name` on the left below it. Enter sends, Shift and Enter makes a new line.
2. Press **Send** and watch the steps: **Repo** if you named one, **Brief**, **Plan**, **Code**, **Assumptions**, **Requirements**, **Design**, **Review** and **Improvement**. Each is one line that says in the end what came out. You can close or reload the page meanwhile: the run goes on. **Stop** ends it.
3. Small questions that the plan leaves open, such as what the page shows for a wrong number, Ideamill settles itself. Each answer stands in its ticket, and with the reason in the brief and
   on the card under **Small things that Ideamill chose. Say so if one is wrong.** You need not confirm these, and they cost no points. What only you can decide, such as money or access, stays open for **Your decisions** on the card. On the page of the session both stand under **Still to decide**.
4. At the end the chat says how many epics and tickets there are, or why it ended earlier. **Go on** continues a run that failed or was stopped.
5. Read the **Roadmap** below it: the milestones, the epics with their tickets, and how many tickets are ready to be built. While the specification as a whole is not
   ready, it says "No ticket can be built yet" instead, with how many decisions are open. Below stand what Ideamill assumed and why, and then
   **Your decisions**: each open question once, with the recommended answer and the reason, and the assumptions that need your yes. Questions about money, law, personal data and access come first, under **Only you can decide this**.
   **Accept all recommendations** settles all of them with one press, and the run goes on: it writes your answers into the tickets and improves the specification. The number on the button says how many decisions it settles.
   Do you want something else? Answer one or all in a message, in your own words. A question without a recommendation always needs a message. If something changed after the card was drawn, nothing is stored and you see the new card.
   If no decision is open but the specification still has too few points, **Improve again** is there instead.
6. The card says to which repo the issues go and whether everybody can read it. Without a repo there are two ways: write one that exists into the field and press
   **Use this repo**, or let Ideamill create a new one on GitHub. For a new one the card proposes a name and you as the owner. It is private and has no licence unless you choose otherwise.
   If the token is missing, the card names the variable. **Download as OpenSpec files** works without one.
7. Press the button, such as **Create 12 issues in owner/name**, or **Create the private repo owner/name and 12 issues in it**. That is your approval of exactly this plan and
   its specification, and what the button names is created at once. If a repo with the new name exists already, nothing in it is changed: choose another name. Ideamill asks
   once more only if a ticket looks like an old issue, or if everybody can read the repo and the card did not say so. At the end each epic and ticket links to its issue.
8. Do you want the tickets built too? That is a second decision, and only for a repo on GitHub with [Proofmill](#proofmill). The card says how many tickets are ready and names each
   other one with its reason. Press **Build with Proofmill**: only the ready tickets get the label `factory`. While the specification is not ready, the button gives nothing and says in one
   sentence how many decisions are open, with a link to them, or how many points are missing, with **Improve again**. What costs the points stands under **Details**. A ready ticket that needs one that is not ready is held back too, and the card says for which it waits.
9. Afterwards the card says what became of each ticket: it waits, is being built, is in review, merged or stuck. It looks when you open the chat and every 5 minutes while it is open.

**Details** opens the same idea [step by step](#step-by-step), where you can change the plan before you press the button. If the plan changed after the card was drawn, nothing is created and you see the new card.

Two switches below the field are off until you turn them on, and the browser remembers them. **Send at once** sends what you said without another press, unless you
typed meanwhile. **Read answers aloud** reads how the run ended and, if the plan is ready, a short summary of the card: how many milestones,
epics and tickets there are, how many tickets are ready to be built, or that none can be built yet and why, and how you can settle the open decisions. **Stop reading**, Escape or speaking ends that.

The side bar has your earlier Quick starts, and you can go on in each of them. It also leads to the other pages: **Step by step**, **Backlog** and **Rules**.

### What it decides itself

- What your sentence leaves out, such as who uses it and what does not belong to it. Each assumption stands on the card with its reason.
- The milestones, the epics, the tickets and their order.
- Small questions that the plan leaves open, each with its reason. They stand on the card under **Small things that Ideamill chose. Say so if one is wrong.** You say so in the chat.
- The requirements, the technical design, and what it improves after its own review.

### What it never does without you

- It approves nothing and writes nothing to GitHub before you press the button in step 7.
- It gives no ticket to Proofmill before you press the button in step 8.
- It does not decide about money, law, personal data or access: such a point stays open and stands on the card.
- It does not read the code of a private repo, unless you allowed that under **Details** before.
- It merges nothing, closes no issue, and changes no issue that somebody edited.

A spoken word never presses one of these buttons.

### Where its limits are

- It asks nothing, so it can understand you wrongly. Read the assumptions before you press the button. If much is unclear, go [step by step](#step-by-step): there it asks.
- A plan is only as good as the model. A specification that is not good enough still gives issues, but none of them goes to Proofmill.
- A run can take long, and at most two work at the same time.
- After Ideamill was closed no run goes on by itself: press **Go on**. While the issues are created, leave the page open.
- It creates a new repo only on GitHub, and only tickets on GitHub can go to Proofmill.
- The demo has no answers for a new idea, so a Quick start fails there. Its prepared idea is under **Step by step**.

### Change the plan in the chat

Do you want something else? Write it in the same chat, such as "leave out the export". Ideamill brings the brief up to date, changes the plan and does the steps after it again.

- The chat then names the tickets that are new, changed or removed, and what was not done with the reason. Below is a new card, which needs its own press of the button.
- The earlier card stays above, but its button is off: it can no longer create anything. Only the newest card says which tickets can be built.
- A ticket that you edited by hand under **Details** changes only if your message names it. One thing leaves it all the same: an open point that your message settles.
- If Ideamill advised against your idea, write why you want it all the same. Then it makes the plan.
- If issues exist already, the card says before you press what happens to them. Missing ones are created. Those that exist get the new text, unless somebody edited, closed or deleted
  them on GitHub. The issues of removed tickets stay open: close them yourself.

## What you need

| Step | You need | Without it |
|---|---|---|
| [1. Install](#1-install) | Git and Go 1.26 or newer | [Docker Compose](container.md) |
| [2. Speech](#2-speech) | `whisper-server` and a microphone | you type |
| [3. Model](#3-model) | Claude Code, a key, or a local model | nothing works but the demo |
| [4. GitHub token](#4-github-token) | an account on GitHub | you can plan, but not publish |
| [5. Start](#5-start) | a browser | |

## 1. Install

```bash
git clone https://github.com/itumor/ideamill.git
cd ideamill
go build -o ideamill ./cmd/ideamill
```

That makes one program, `ideamill`, with the page inside. The commands below run in this folder.

## 2. Speech

Speech is optional. A [whisper.cpp](https://github.com/ggml-org/whisper.cpp) server on your machine turns it into text. On a Mac with Homebrew:

```bash
brew install whisper-cpp
curl -L -o ggml-base.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-base.bin
whisper-server -m ggml-base.bin -l auto --port 8178
```

Leave it running and use a second terminal for the rest. On another system, build `whisper-server` as the page of whisper.cpp says, and start it with the
same last line. Ideamill looks for it at `http://127.0.0.1:8178`; `--whisper` names another address, and then
the port of the command must be the one of that address. To do without speech, start with `--whisper ""`.

## 3. Model

Choose one:

| Model | Before the start | Start |
|---|---|---|
| Claude Code, the default | Install it, run `claude` once and log in | `./ideamill serve` |
| Anthropic with a key | `export ANTHROPIC_API_KEY=...` | `./ideamill serve --llm anthropic --model NAME` |
| OpenAI with a key | `export OPENAI_API_KEY=...` | `./ideamill serve --llm openai --model NAME` |
| Ollama on this machine | Load a model there, and run `unset OPENAI_API_KEY` if it is set | `./ideamill serve --llm openai --llm-url http://localhost:11434/v1 --model NAME` |

`NAME` is the name of a model of that provider. Keys come only from the environment: there is no flag for them, and Ideamill never stores them.

With Claude Code, Ideamill does not use your own settings of it: your `CLAUDE.md`, plugins and default model do not count. The default model of your
account answers, or the one you name with `--model NAME`. After the first answer the terminal names it, as in `The model claude-opus-5-6 answers.`

## 4. GitHub token

Without a token Ideamill reads public repos only and publishes nothing. Make a
[fine-grained token](https://github.com/settings/personal-access-tokens/new) with an end date, choose "Only select repositories" and only the repo that gets
the tickets, and give it these rights:

| Right of the repo | Access | For |
|---|---|---|
| Issues | read and write | issues, links and labels, also those for Proofmill |
| Contents | read | README, names of files, and code |
| Pull requests | read | what became of the tickets |
| Metadata | read | GitHub adds it by itself |

Two buttons need more. Give these rights only if you use them:

- "Bring the specification into the repo" needs Contents and Pull requests with write access.
- "Create the repo" needs Administration and Contents with write access, for all repos of the owner, because the new one cannot be selected yet.

This table follows the calls that Ideamill makes; it was not tried with each right alone. If GitHub refuses a call, the page says so. `ideamill doctor` proposes
a classic token with the scope `public_repo`, or `repo` for private repos. That works too, but it opens every repo that you can write to.

```bash
export IDEAMILL_GITHUB_TOKEN=...
```

To publish to GitLab or Jira instead, see the settings in [container.md](container.md). The variables are the same without Docker.

## 5. Start

Set the variables in the same terminal, then start. This is the line for Claude Code; for another model take yours from [step 3](#3-model):

```bash
./ideamill serve
```

It prints `Ideamill is ready:` and an address, usually <http://127.0.0.1:8480>. Open that in the browser: [Quick start](#quick-start) is the first page. Ctrl-C ends the program.

What is missing says the doctor, in another terminal with the same variables and flags:

```bash
./ideamill doctor
```

It checks model, speech, GitHub and the data folder, and asks no paid question. Your sessions are in the folder `data` below the one in which you
started; `--data` names another one. `./ideamill serve -h` shows all flags.

## Step by step

Here Ideamill asks, and you see and decide each step. From Quick start the side bar leads here, and **Details** opens the idea of a chat. The address is `#/`.
Under the name of the idea stands **Parts of this idea**: one link for each part of the page, such as **Interview**, **Quality** or **Build**. It stays at the top while you scroll. In a narrow
window it is one line: press it to open the list.

1. Press **New idea**, give it a name, and choose how much Ideamill decides itself. "Guided" asks everything that matters.
2. If there is a repo already, write `owner/name` under **Repo** and press **Read the repo**. Otherwise leave it empty.
3. Say what you want: press **Tap or hold to speak**, or type and press **Send**, Ctrl+Enter or Cmd+Enter. Spoken words are sent 2 seconds after they appear; a change or Escape keeps them
   in the field. The browser asks once whether the page may use the microphone.
4. Answer the questions. Each has a recommended answer that you can accept. On the side grows the **Brief**: what is settled so far. Press **Confirm** at each assumption that is right, or **Confirm all**: that
   takes no time, and they become decisions. **Correct** puts the start of a message into the field, and you write what is true instead.
   What Ideamill chose for small questions stands below, under **Small things that Ideamill chose. Say so if one is wrong.** It needs no confirmation and has only **Correct**.
5. Press **Make the plan from the brief**. It gives milestones, epics and tickets with their order. Change them by hand, or under **Change the plan by talking**.
6. Answer what stands under **Still to decide** below the plan. Each open question has a recommended answer with the reason. Press **Take this answer**, type another one first, or press
   **Take all recommendations**. What Ideamill settled by itself stands there too; **Correct** replaces it. The recommendations and what you typed are still there when the page is loaded again.
   **Recommend an answer to each question** is there if a question has no recommendation yet, and asks the model only for those. **Recommend again** asks for all and replaces the old ones.
   If Ideamill finds the same question several times in different words, it stands there once, and your answer counts for all of them.
7. Press **Write the specification**. It is needed for Proofmill and makes better issues, but you can publish without it. The page says how many questions are still open: with answers it gets
   better, but you can start all the same. Beside that it says how many assumptions are not confirmed, with a link to them. It can take long, and new questions can come from it. They stand under **Still to decide** too.
8. Read the result and press **Approve the plan**. To change a requirement, open **Correct the requirements**: it is one line until you need it. If the plan or its specification changes later, it needs a new approval.
   If you changed the specification after its review, the page says so: press **Review again** under **Quality** before you trust the points.

## Publish

1. Without a repo, write one under **Repo** and press **Read the repo** now, or create one under **New repo**.
2. Press **Show what will be created**. Ideamill reads from GitHub and lists epics, tickets and links. Nothing is written yet. It also says whether the repo is
   public, and names issues that look like one of your tickets.
3. Press **Create the issues on GitHub**. It takes a few seconds for each issue.

**Bring the specification into the repo** then opens a pull request with the specification as files, if you want them there. Ideamill merges nothing.

## Proofmill

Creating a ticket is not the permission to build it, so this is a second approval. It works only with GitHub.

1. Set up [Proofmill](https://github.com/itumor/proofmill) for the repo, with `features.after_labels: { on: true }`. Without that a ticket does not wait for those before it.
2. Look at **Quality**. Every mandatory check must pass: for example a specification with at least 90 points, no open question, and no change since its review.
   [From an idea to a ready specification](specification.md#the-gate) lists them.
3. Under **Build**, choose tickets and press **Build with Proofmill**. Until the whole specification is ready, no ticket is offered there: the page says what is missing first and links to it.
   They get the label `factory`, which starts the work, and labels for the order.
   What Proofmill has already or what is closed stands under **Given already or finished**, as far as **Progress** knows it.
4. **Progress** shows what became of them. Under **How is it?** say what you think of the result, and **Backlog** proposes the next steps from that.

## What goes where

The top of the page says who gets your words for the model. These are all the ways on which words leave your machine:

| What | Goes to | When |
|---|---|---|
| Your recording | the whisper.cpp server on this machine. To another one only if you start with `--whisper-remote` | you stop speaking |
| What you say or type, notes, and the brief | the model | you send a message or start from notes, or you send an idea in **Quick start** (`#/quick`) or press **Go on** there, or a program does that with `POST /api/sessions/{id}/quick`. With "Send what I said after 2 seconds" or **Send at once**, and in a conversation, this happens without another press |
| README, `AGENTS.md` or `CLAUDE.md`, names of files and open issues of the repo, **also of a private one** | the model | with each message after **Read the repo**, and in a run with a repo |
| Your messages, brief, plan and specification | the model | you press a button that makes, changes, writes or improves them, or you answer the open questions, or a program does that with `POST /api/sessions/{id}/settle`. After a plan was made and after improving, the page asks for recommended answers by itself if questions are open. What you started goes on when the page is closed. A run does all of it after one message |
| Some files of the code, 12 at most in one reading | the model | you press **Read the code** or **Write the specification**, or in a run. For a private repo only after you ticked that the model may get its code |
| Feedback, and what became of the tickets with comments of the factory | the model | you press **Send what I think**, **Look for proposals** or **Look for rules** |
| The answer that is read aloud | perhaps the maker of the voice: the browser takes a voice on this machine if it has one for the language | only with the switch **Conversation**, or **Read answers aloud** in Quick start |
| The name of the repo | GitHub, or GitLab or Jira if you chose that | you read the repo or look at what will be created, in a run with a repo, and when you open a **Quick start** that is ready. Without a repo that only asks GitHub whose token it is |
| Plan, requirements, assumptions, and quotes from the code | GitHub, or GitLab or Jira if you chose that, as issues. **In a public repo everybody can read them** | you press **Create the issues on GitHub**, or in Quick start the button that names them, such as **Create 12 issues in owner/name** |
| Brief and plan as files | GitHub | you press **Create the repo**, in Quick start **Create the private repo owner/name and 12 issues in it**, or **Bring the specification into the repo** |
| Labels | GitHub | you press **Build with Proofmill**, on the page of a session or in Quick start |

- **The model** is Anthropic for Claude Code and for `--llm anthropic`, and the server in `--llm-url` for `--llm openai`; without an address that is OpenAI. With Ollama on this
  machine nothing leaves it, except for models whose name ends in "-cloud" or ":cloud".
- **By itself** Ideamill asks GitHub every 5 minutes for the progress of the session that is open. In the backlog you can also let it look for proposals by itself, and publish small
  repairs by itself. Both are off until you turn them on.
- **Sessions** stay in the data folder. Recordings are never written to the disk. Keys and tokens go only to the service that they belong to, never to the page or into a prompt.

## Questions and answers

### There is no microphone, or speech does not work

You can always type. To speak, go by what the page says below the button. In **Quick start** the button is off meanwhile; press it to try again:

- **The microphone is forbidden:** allow it for this page in the settings of the browser, and of the system.
- **None was found, or it does not start:** connect one, or close other programs that use it.
- **The browser gives no microphone to this address:** open Ideamill at `localhost` or `127.0.0.1`. Browsers give it to no other address without HTTPS.
- **No speech server runs:** nothing was recorded. The page shows the command that starts the server at the address that Ideamill uses, and where to get the
  file of the model, as in [step 2](#2-speech). Press the button again when it runs: the page need not be loaded again. The demo has no speech.
- **Your words were not written down:** the speech server stopped or could not handle the recording. `./ideamill doctor` says whether it answers. The
  recording stays in the page: **Try again** sends the same one, and **Discard** drops it. A new recording takes its place, and it is gone when you close
  or reload the page.
- **Nothing was heard:** speak closer to the microphone, and check which one the system uses.

### The model gives no answer

An answer can take minutes. One call ends after 5 minutes, and an answer that cannot be used is asked for once more. Then the page says that the model gave no
usable answer. The session is as it was before, and your message is still in the page: press **Try again**.

If you reload or close the page while the model works, the step goes on. When you open the idea again, a line at the top says what runs and for how long, and **Stop** ends it.
At the end the result or the problem appears by itself. Only feedback and proposals for changes of the plan end when you leave the page.
A message that you typed or spoke and did not send stands in its field again after a reload, until you close the tab.
Until the step has ended, another one is refused with a sentence that names what to wait for. Only when Ideamill itself is closed the step ends without a result.

If trying again does not help:

1. Look at the terminal in which Ideamill runs: it names the reason.
2. Run `./ideamill doctor` with the same variables and flags. It finds a wrong key, an unknown model and a server that is not running.
3. With Claude Code, run `claude` once: the doctor cannot see whether you are logged in. A login that is made only in its settings, such as
   `apiKeyHelper`, does not count here: log in with `claude`, or take a model with a key from [step 3](#3-model).
4. With a local model, try another one: it may be too slow, or unable to answer in the form that Ideamill needs.

A run of **Quick start** tries such a step once more by itself. If it ended all the same, or if you stopped it or closed Ideamill meanwhile, open its chat and press
**Go on**, or send `POST /api/sessions/{id}/quick` with `{}`: it goes on where it ended and does not pay again for what is done. After a restart no run goes on by itself.

### Publishing stopped in the middle

Nothing is lost, and no issue is created twice. Ideamill notes each issue before it goes on, and each has a hidden line by which it is found again.

1. If the page names a reason, such as a token that is not accepted, repair that first. For a new token, set the variable and start Ideamill again.
2. Open the session and press **Go on**. It shows what is still missing and writes nothing yet.
3. Press **Go on** again. It creates the rest.

In **Quick start** open the chat again and press the same button: it says how many issues are missing and creates only those. If a new repo was not
finished, it goes on with that one and creates no second. Leave the page open while it works, because closing
it stops the publishing.

Do not change the plan in between: a changed plan needs a new approval first. Giving tickets to Proofmill can be repeated in the same way: what has the label already is left alone.

### How do I undo something?

Ideamill deletes no session, no issue and no repo. What is on GitHub you take back there.

| Undo | How |
|---|---|
| A change of the plan that is not saved | **Drop my changes** |
| An approval | Change the plan and save it. The approval ends, and also changing it back needs a new one |
| A session | **Archive** takes it out of the list. **Show archived** below the list leads to it, and there **Bring back** returns it |
| Published issues | Close them on GitHub. Ideamill leaves closed issues alone. One that was deleted is not created again |
| One ticket of a published plan | Take it out of the plan, approve and publish again. Its issue stays: close it on GitHub |
| A ticket for Proofmill | Take the label `factory` away on GitHub. If work has begun, look in Proofmill, and close the pull request if there is one |
| The pull request with the specification | Close it on GitHub |
| A rejected proposal | **Take back** in the backlog |
| Looking and publishing by itself | **Stop everything** in the backlog. Issues that are there stay |
| The code of a private repo for the model | Take the tick away and press **Read the code**. What the model got before cannot be called back |
| Everything on this machine | End Ideamill and delete the data folder. **This cannot be undone**, and the issues on GitHub stay |
