// Reading the code that the plan touches. Below the plan a button lets the model choose files of the repo; the page
// lists what was read, what was left out and what the files prove. A private repo needs a tick first.
import { isOnGitHub } from "./plan.mjs";
import { readCode, readHealth, readSession } from "./sessions.mjs";
import { noStep } from "./step.mjs";

// allowText says who gets the code of a private repo. receiver is llm_sends_to of the server.
export const allowText = (repo, receiver) =>
  receiver ? `${repo} is private. Ideamill may send its code to ${receiver}.` : `${repo} is private. The model may get its code, which stays on this machine.`;

const nameAndReason = ({ path, reason }) => ({ text: `${path}: ${reason}` });

// whatWasFound returns the parts to show for a session. A part has a text or items, and an item can have a quote.
export function whatWasFound({ repo, code }) {
  const found = code?.[repo];
  if (!found) return [];
  if (!found.commit) return found.private && !found.allowed ? [{ title: `Code of ${repo}`, text: "No code was read: the repo is private, and nobody allowed it yet." }] : [];
  const { commit, files, left_out: leftOut, evidence } = found;
  const read = { title: `Files that were read at commit ${commit.slice(0, 7)}`, items: files.map(nameAndReason) };
  if (!files.length) read.text = "No code was read.";
  const parts = [read];
  if (leftOut.length) parts.push({ title: "Files that were left out", items: leftOut.map(nameAndReason) });
  if (evidence.length) parts.push({ title: "What the code says", items: evidence.map(({ id, file, line, quote, says }) => ({ text: `${id}: ${says} (${file}, line ${line})`, quote })) });
  else if (files.length) parts.push({ title: "What the code says", text: "The model found nothing in these files that matters for the plan." });
  return parts;
}

const canRead = (session) => Boolean(session?.plan && session.repo) && isOnGitHub(session.repo);

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

function make(tag, text) {
  const element = document.createElement(tag);
  element.textContent = text;
  return element;
}

// startCode connects the controls. changed gets the session after a call. step is the line of step.mjs. The result's
// show draws a session, or puts it away for null.
export function startCode(changed, step = noStep) {
  const states = new Map(); // id of a session -> what the page knows about its call
  let shown = null;
  let drawn = ""; // what stands in the list, so that a selection in it stays

  // A tick, a question or an error about another repo is over, so the state starts again with the repo.
  function stateOf({ id, repo }) {
    if (states.get(id)?.repo !== repo) {
      // allow is null until the person changes the tick; receiver is null until the server said who gets the code
      states.set(id, { repo, allow: null, receiver: null, asking: false, working: false, problem: "", done: "" });
    }
    return states.get(id);
  }

  const isPrivate = (session) => Boolean(session.code?.[session.repo]?.private);
  const isShown = (state) => shown !== null && states.get(shown.id) === state;

  function show(session) {
    shown = session;
    if (!session) return;
    draw();
    if (canRead(session) && isPrivate(session)) askReceiver(stateOf(session));
  }

  // The tick appears only when it can say who gets the code.
  async function askReceiver(state) {
    if (state.receiver !== null || state.asking) return;
    state.asking = true;
    try {
      state.receiver = (await readHealth()).llm_sends_to ?? "";
    } catch (error) {
      state.problem = error.message;
    }
    state.asking = false;
    if (isShown(state)) draw();
  }

  async function send() {
    const session = shown;
    const { id, repo } = session;
    const state = stateOf(session);
    if (state.working || step.busy(id)) return;
    Object.assign(state, { working: true, problem: "", done: "" });
    const ended = step.begin(id, "code");
    draw();
    let newer = null;
    let failure = null;
    try {
      // Only a tick that the page shows counts.
      const allow = isPrivate(session) && state.receiver !== null ? state.allow ?? undefined : undefined;
      newer = await readCode(id, repo, allow);
      state.allow = null; // the session has it now
      state.done = newer.code?.[repo]?.files.length ? "The code was read." : "No code was read.";
    } catch (error) {
      failure = error;
      state.problem = error.message;
      // The server found out that the repo is private: the session says so now, and the tick appears.
      if (error.status === 403) newer = await readSession(id).catch(() => null);
    }
    state.working = false;
    ended(failure);
    if (shown?.id !== id) return;
    if (newer) changed(newer); // calls show
    else draw();
  }

  function draw() {
    $("code").hidden = !canRead(shown);
    if (!canRead(shown)) return;
    const state = stateOf(shown);
    const ask = isPrivate(shown) && state.receiver !== null;
    $("code-choice").hidden = !ask;
    if (ask) write("code-allow-label", allowText(shown.repo, state.receiver));
    $("code-allow").checked = ask && (state.allow ?? shown.code[shown.repo].allowed);
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working || step.busy(shown.id)) $("code-send").setAttribute("aria-disabled", "true");
    else $("code-send").removeAttribute("aria-disabled");
    $("code-working").hidden = state.working && step.shows;
    write("code-working", state.working ? "The model chooses files and Ideamill reads them. This can take some minutes." : state.done);
    write("code-problem", state.problem);
    const parts = whatWasFound(shown);
    const text = JSON.stringify(parts);
    if (text !== drawn) $("code-read").replaceChildren(...parts.map(drawPart));
    drawn = text;
  }

  function drawPart({ title, text, items = [] }) {
    const part = make("section", "");
    part.append(make("h4", title));
    if (text) part.append(make("p", text));
    if (items.length) {
      const list = make("ul", "");
      list.append(...items.map((item) => {
        const line = make("li", item.text);
        if (item.quote) line.append(make("pre", item.quote));
        return line;
      }));
      part.append(list);
    }
    return part;
  }

  $("code-allow").addEventListener("change", () => { stateOf(shown).allow = $("code-allow").checked; });
  $("code-send").addEventListener("click", send);
  step.listen((id) => { if (shown?.id === id) draw(); });

  return { show };
}
