// The decisions that need no requirement because they are not about what the program does. The model names them with a
// reason; the page lists them below the requirements, and a person can say that one of them needs a requirement.
import { needRequirement } from "./sessions.mjs";

const words = (text) => String(text).split(/\s+/).filter(Boolean).join(" ");

// decisionsOf returns [{id, text, reason}] by number. An entry counts only for the text that it was written for, and not
// after a person took it away.
export function decisionsOf({ statements, no_requirement: entries }) {
  return Object.entries(entries ?? {})
    .filter(([id, { text, needed }]) => {
      const now = statements?.[id];
      return !needed && now && !now.gone && words(now.text) === words(text);
    })
    .map(([id, { text, reason }]) => ({ id, text, reason }))
    .sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1)));
}

const hasSpec = (session) => Boolean(session?.plan) && Object.keys(session.specs ?? {}).length > 0;

const $ = (id) => document.getElementById(id);

function make(tag, text = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  return element;
}

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

// startNoRequirement returns show, which draws a session, or puts it away for null. changed gets the session after the
// person took an entry away.
export function startNoRequirement(changed) {
  let shown = ""; // id of the session
  let drawn = ""; // what the list shows, so that an equal one keeps the focus
  let sending = false;

  function show(session) {
    const id = session?.id ?? "";
    if (id !== shown) say(""); // what was said is about another session
    shown = id;
    const list = hasSpec(session) ? decisionsOf(session) : [];
    const signature = JSON.stringify([id, list]);
    if (signature !== drawn) {
      drawn = signature;
      $("norequirement-list").replaceChildren(...list.map((one) => drawDecision(id, one)));
    }
    $("norequirement-list").hidden = !list.length;
    $("norequirement-help").hidden = !list.length;
    // After the last entry is gone, what was said about it stays readable.
    $("norequirement").hidden = !list.length && !$("norequirement-done").textContent;
  }

  function say(done, problem = "") {
    write("norequirement-done", done);
    write("norequirement-problem", problem);
  }

  function drawDecision(id, { id: number, text, reason }) {
    const item = make("li");
    const button = make("button", "It needs a requirement");
    button.setAttribute("type", "button");
    button.setAttribute("aria-label", `It needs a requirement: ${number}`);
    button.addEventListener("click", () => need(id, number));
    item.append(make("strong", number), `: ${text}`, make("p", `Reason: ${reason}`), button);
    return item;
  }

  // need takes one entry away. The person may open another session meanwhile, and then nothing is shown.
  async function need(id, number) {
    if (sending) return;
    sending = true;
    say("");
    try {
      const session = await needRequirement(id, number);
      if (id !== shown) return;
      say(`${number} needs a requirement now. Until one carries it, it is a gap.`);
      changed(session); // calls show
      $("norequirement-title").focus(); // the button is gone, and the focus with it
    } catch (error) {
      if (id === shown) say("", error.message);
    } finally {
      sending = false;
    }
  }

  return { show };
}
