// "How is it?": what a person says about the published result, for the whole or for one ticket. Ideamill says what it
// understood, or asks back once. The words of the person stay as they are; voice.mjs can write them into the field.
import { makeBold, writeBold } from "./bold.mjs";
import { nameOf } from "./plan.mjs";
import { sendFeedback } from "./sessions.mjs";
import { noStep, stoppedHere } from "./step.mjs";

const whole = "The whole";
const numberOf = (id) => Number(id.slice(1)); // F12 -> 12

const ticketName = ({ plan }, key) => {
  if (!key) return whole;
  const ticket = plan?.tickets.find((one) => one.key === key);
  return ticket ? nameOf(ticket) : key; // the ticket can have left the plan
};

// entriesOf returns all feedback of a session, the newest first.
export function entriesOf(session) {
  return Object.entries(session.feedback ?? {})
    .sort(([a], [b]) => numberOf(b) - numberOf(a))
    .map(([id, entry]) => ({ ...entry, id, about: ticketName(session, entry.ticket) }));
}

// openQuestion returns the newest feedback whose question waits for an answer. skipped holds the numbers of those that
// the person does not want to answer now.
export const openQuestion = (session, skipped = new Set()) =>
  entriesOf(session).find(({ id, question, answer }) => question && !answer && !skipped.has(id));

const canSay = (session) => session?.stage === "published" && Boolean(session.plan);

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

// startFeedback connects the controls. changed gets the session after a call. step is the line of step.mjs. The result's
// show draws a session, or puts it away for null.
export function startFeedback(changed, step = noStep) {
  const states = new Map(); // id of a session -> what the page knows beside it
  let shown = null;
  let drawnList = ""; // what stands in the list, so that a selection in it stays
  let drawnTickets = "";

  function stateOf(id) {
    if (!states.has(id)) states.set(id, { draft: "", ticket: "", skipped: new Set(), working: false, problem: "", done: "" });
    return states.get(id);
  }

  function show(session) {
    if (session?.id !== shown?.id) {
      // What is in the field belongs to the session in which it was written.
      if (shown) stateOf(shown.id).draft = $("feedback-text").value;
      if (session) $("feedback-text").value = stateOf(session.id).draft;
    }
    shown = session;
    draw();
  }

  async function send() {
    const { id } = shown;
    const state = stateOf(id);
    const text = $("feedback-text").value;
    if (state.working || step.busy(id) || !canSay(shown)) return;
    if (text.trim() === "") {
      state.problem = "Say or write first how it is: the field is empty.";
      draw();
      return;
    }
    const question = openQuestion(shown, state.skipped);
    Object.assign(state, { working: true, problem: "", done: "" });
    const giveUp = new AbortController(); // the work in the server ends with its request
    const ended = step.begin(id, "feedback", () => giveUp.abort());
    draw();
    let newer = null;
    let failure = null;
    try {
      newer = await sendFeedback(id, question ? { text, answers: question.id } : { text, ticket: state.ticket }, giveUp.signal);
      state.done = openQuestion(newer, state.skipped) ? "Your words are kept. Ideamill asks back." : "Your words are kept.";
    } catch (error) {
      failure = error;
      state.problem = giveUp.signal.aborted ? stoppedHere : error.message; // the words stay in the field
    }
    state.working = false;
    ended(failure);
    const open = shown?.id === id;
    if (newer) {
      // Who wrote on meanwhile keeps that.
      if (!open && state.draft === text) state.draft = "";
      if (open && $("feedback-text").value === text) $("feedback-text").value = "";
    }
    if (!open) return;
    if (newer) changed(newer); // calls show
    else draw();
  }

  function draw() {
    const entries = shown ? entriesOf(shown) : [];
    const asks = canSay(shown);
    $("feedback").hidden = !asks && entries.length === 0;
    if ($("feedback").hidden) return;
    $("feedback-form").hidden = !asks; // what was said stays visible when the plan is changed
    const state = stateOf(shown.id);
    if (asks) drawForm(state);
    $("feedback-working").hidden = state.working && step.shows;
    write("feedback-working", state.working ? "Ideamill is reading what you said. This can take a minute." : state.done);
    write("feedback-problem", state.problem);
    const text = JSON.stringify([shown.id, entries]);
    if (text !== drawnList) $("feedback-list").replaceChildren(...entries.map(drawEntry));
    drawnList = text;
  }

  function drawForm(state) {
    const question = openQuestion(shown, state.skipped);
    $("feedback-about").hidden = Boolean(question); // an answer belongs to the ticket of its question
    $("feedback-skip").hidden = !question;
    writeBold($("feedback-question"), question ? `About ${question.about}: ${question.question}` : "");
    write("feedback-label", question ? "Your answer" : "What you think");
    drawTickets(state);
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working || step.busy(shown.id)) $("feedback-send").setAttribute("aria-disabled", "true");
    else $("feedback-send").removeAttribute("aria-disabled");
  }

  function drawTickets(state) {
    const { tickets } = shown.plan;
    if (!tickets.some(({ key }) => key === state.ticket)) state.ticket = "";
    const choices = [["", whole], ...tickets.map((ticket) => [ticket.key, nameOf(ticket)])];
    const text = JSON.stringify(choices);
    if (text !== drawnTickets) {
      $("feedback-ticket").replaceChildren(...choices.map(([key, name]) => {
        const option = make("option", name);
        option.setAttribute("value", key);
        return option;
      }));
    }
    drawnTickets = text;
    $("feedback-ticket").value = state.ticket;
  }

  function drawEntry({ about, at, said, understood, question, answer }) {
    const item = make("li");
    const head = make("p", `${about}, `, "who");
    const time = make("time", new Date(at).toLocaleString());
    time.setAttribute("datetime", at);
    head.append(time);
    item.append(head, make("p", said, "said own"));
    if (question) item.append(make("p", "Ideamill asked", "who"), makeBold("p", question, "said"));
    if (answer) item.append(make("p", "Your answer", "who"), make("p", answer, "said own"));
    item.append(make("p", question && !answer ? "Ideamill understood so far" : "Ideamill understood", "who"), makeBold("p", understood, "said"));
    return item;
  }

  step.listen((id) => { if (shown?.id === id) draw(); });
  $("feedback-form").addEventListener("submit", (event) => {
    event.preventDefault();
    send();
  });
  $("feedback-ticket").addEventListener("change", () => { stateOf(shown.id).ticket = $("feedback-ticket").value; });
  $("feedback-skip").addEventListener("click", () => {
    const state = stateOf(shown.id);
    if (state.working) return; // the answer is on its way
    const question = openQuestion(shown, state.skipped);
    if (question) state.skipped.add(question.id);
    state.done = "";
    draw();
    // The button can be gone, and the focus with it.
    $("feedback-text").focus();
  });

  return { show };
}
