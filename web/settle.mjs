// "Still to decide": the open questions of the plan below it, each with the recommended answer, and what Ideamill settled by
// itself. The person takes a recommendation, writes another answer, or corrects one of Ideamill. Go writes it into the tickets.
import { makeBold, withoutStars } from "./bold.mjs";
import { keepAnswers, readAnswers } from "./draft.mjs";
import { plainWords } from "./interview.mjs";
import { readSession, settleQuestions } from "./sessions.mjs";
import { noStep } from "./step.mjs";

const openPointMark = "Open point: "; // as in internal/session

// wordsOf is the same for texts that differ only in case, spaces and signs around words, like quality.Words.
const wordsOf = (text) => text.toLowerCase().split(/\s+/).map((word) => word.replace(/^["'`.,;:!?()„“”‘’*]+|["'`.,;:!?()„“”‘’*]+$/g, "")).filter(Boolean).join(" ");

// openQuestions returns {text, tickets, texts} of each question that POST /settle would collect, by the rules of settle.Collect:
// those of the tickets, and those that improving added to the interview and to the open points of the brief. Questions that
// ask the same are one, as in settle.Group: texts has all of their words, and text those of the first one that is open.
export function openQuestions(session) {
  const found = new Map(); // the words of a question -> what is returned
  const add = (text, key) => {
    const words = wordsOf(text);
    if (!found.has(words)) found.set(words, { text, tickets: [] });
    const { tickets } = found.get(words);
    if (key !== undefined && !tickets.includes(key)) tickets.push(key);
  };
  if (!session?.plan) return [];
  for (const { key, open } of session.plan.tickets ?? []) {
    for (const text of open ?? []) if (text.trim() !== "") add(text, key);
  }
  const asked = new Set(Object.values(session.revisions ?? {}).flatMap((revision) => revision.asked ?? []).map(({ text }) => wordsOf(text)));
  for (const { id, text } of session.questions ?? []) {
    if (asked.has(wordsOf(text ?? "")) && id?.startsWith("improve-")) add(text);
  }
  // Improving also notes what the interview had left open before, and that stays a matter of the interview.
  const marked = (text) => (text.startsWith(openPointMark) ? [text.slice(openPointMark.length)] : []);
  const ofInterview = new Set(Object.values(session.statements ?? {})
    .filter(({ kind, message, gone }) => kind === "risk" && message !== -1 && !gone).flatMap(({ text }) => marked(text)).map(wordsOf));
  for (const text of (session.brief?.risks ?? []).flatMap(marked)) {
    if (asked.has(wordsOf(text)) && !ofInterview.has(wordsOf(text))) add(text);
  }
  return grouped(found, session);
}

// grouped makes one entry of each group of the session, at the place of its first question.
function grouped(found, session) {
  const groupOf = new Map(Object.values(session.same_questions ?? {}).flatMap((texts) => texts.map((text) => [wordsOf(text), texts])));
  const done = new Set();
  const list = [];
  for (const [words, { text, tickets }] of found) {
    if (done.has(words)) continue;
    const members = (groupOf.get(words) ?? []).map(wordsOf).filter((one) => found.has(one));
    if (members.length < 2) {
      list.push({ text, tickets, texts: [text] });
      continue;
    }
    members.forEach((one) => done.add(one));
    const all = members.map((one) => found.get(one));
    const keys = new Set(all.flatMap((one) => one.tickets));
    list.push({
      text: all[0].text, tickets: (session.plan.tickets ?? []).map(({ key }) => key).filter((key) => keys.has(key)), texts: all.map((one) => one.text),
    });
  }
  return list;
}

// settledAlone returns {id, question, answer, reason} of what Ideamill settled by itself.
export const settledAlone = (session) =>
  Object.entries(session?.settled ?? {}).filter(([, { by }]) => by === "ideamill").map(([id, one]) => ({ ...one, id }));

export const openText = (n) => (n === 1 ? "1 question is open." : `${n} questions are open.`);

// beforeWriting says what to do before the specification is written, or "" if nothing is open.
export const beforeWriting = (n) => (n === 0 ? ""
  : `${openText(n)} Answer ${n === 1 ? "it" : "them"} first under "Still to decide": that gives a better specification. You can also start without that.`);

const $ = (id) => document.getElementById(id);

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

function makeButton(text, label, type, action) {
  const button = make("button", text);
  button.setAttribute("type", type);
  button.setAttribute("aria-label", `${text}: ${label}`);
  if (action) button.addEventListener("click", action);
  return button;
}

// startSettle connects the controls. changed gets the session after a call, while it is open. step is the line of step.mjs.
// unsaved tells whether the plan of a session has edits that nobody saved, because an answer changes the saved plan.
// The result has show, which draws a session or puts it away for null, and ask, which gets the recommendations for a
// session if something is open. Opening a session never asks the model.
export function startSettle(changed, step = noStep, unsaved = () => false) {
  const states = new Map(); // id of a session -> what the page knows beside it
  let shown = null;
  let drawn = ""; // what stands in the page, so that the focus stays while nothing changes
  let field = null; // the field of the correction that was drawn last
  let senders = []; // the buttons that the server would refuse while a step runs

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        list: null, // {signature, questions}: the answer of the server about these open questions
        drafts: readAnswers(id), // id of a question -> the answer that the person types, also before the page was loaded again
        correcting: "", // id of the answer of Ideamill whose field is open
        working: "", problem: "", done: "",
      });
    }
    return states.get(id);
  }

  const signatureOf = (session) => JSON.stringify(openQuestions(session));

  // questionsOf returns the open questions with the recommendations that the session has. The others are as the server sent
  // them last, or only their texts if it was not asked about these.
  function questionsOf(session) {
    const stored = session.recommendations ?? {};
    const entry = (id, { question, answer, reason }) => ({ id, question, answer, reason });
    const { list } = stateOf(session.id);
    if (list?.signature === signatureOf(session)) return list.questions.map((one) => entry(one.id, stored[one.id] ?? one));
    const byWords = new Map(Object.entries(stored).map(([id, one]) => [wordsOf(one.text), entry(id, one)]));
    return openQuestions(session).map(({ text }) => byWords.get(wordsOf(text)) ?? entry("", { question: text, answer: "", reason: "" }));
  }

  // remember keeps what the server sent. A question that comes without its recommendation keeps the one from before.
  function remember(state, session, questions) {
    const old = new Map((state.list?.questions ?? []).map((one) => [one.id, one]));
    state.list = { signature: signatureOf(session), questions: questions.map((one) => (one.answer ? one : old.get(one.id) ?? one)) };
  }

  // send gives the answers to the server. Without any it asks for the recommendations that are missing, or with again for all.
  async function send(id, answers, words, again = false) {
    const state = stateOf(id);
    if (state.working || step.busy(id)) return;
    if (answers.length && unsaved(id)) {
      Object.assign(state, { problem: "Save your changes of the plan or drop them first: an answer changes its tickets.", done: "" });
      drawState();
      return;
    }
    Object.assign(state, { working: words, problem: "", done: "" });
    const ended = step.begin(id, "settle");
    if (isOpen(id)) drawState();
    let session = null;
    let failure = null;
    try {
      const result = await settleQuestions(id, answers, again);
      ({ session = null } = result);
      if (session) remember(state, session, result.questions ?? []);
      for (const one of answers) state.drafts.delete(one.id);
      keepAnswers(id, state.drafts);
      if (answers.some((one) => one.id === state.correcting)) state.correcting = "";
      state.problem = result.failed ?? "";
      state.done = session ? doneText(session, answers, result.settled ?? 0) : "";
    } catch (error) {
      failure = error;
      state.problem = error.message;
      // Something changed meanwhile: get it, so that the person can look at it.
      if (error.status === 409) session = await readSession(id).catch(() => null);
    }
    state.working = "";
    ended(failure);
    if (!isOpen(id)) return;
    if (session) changed(session); // calls show
    else draw();
  }

  function doneText(session, answers, settled) {
    if (!settled) return "";
    const what = settled === 1 ? "1 answer" : `${settled} answers`;
    const again = Object.keys(session.specs ?? {}).length ? " Write the specification again, so that it has this too." : "";
    return (answers.length ? `The plan has your ${settled === 1 ? "answer" : "answers"} now.` : `Ideamill settled small questions by itself: ${what}.`) + again;
  }

  const isOpen = (id) => shown?.id === id;

  async function ask(session, again = false) {
    if (openQuestions(session).length) await send(session.id, [], "Ideamill is looking for an answer to each open question. This can take a few minutes.", again);
  }

  const answering = "Ideamill is writing the answers into the tickets. This can take a few minutes.";

  // answerOf returns what is sent for a question: the words of the person, or else the recommendation. The reason belongs to
  // the recommendation only.
  function answerOf({ id, question, answer, reason }) {
    const own = (stateOf(shown.id).drafts.get(id) ?? "").trim();
    return own === "" || own === answer ? { id, question, answer, reason } : { id, question, answer: own, reason: "" };
  }

  function takeAll() {
    const answers = questionsOf(shown).map(answerOf).filter(({ answer }) => answer !== "");
    if (answers.length) send(shown.id, answers, answering);
  }

  function show(session) {
    shown = session;
    draw();
  }

  // draw builds the lists again only if they say something else. What was typed stays in drafts.
  function draw() {
    const questions = shown ? questionsOf(shown) : [];
    const alone = settledAlone(shown);
    $("settle").hidden = !shown?.plan || questions.length + alone.length === 0;
    const text = JSON.stringify([shown?.id, questions, alone, shown && stateOf(shown.id).correcting]);
    if (text !== drawn) {
      drawn = text;
      const inside = $("settle").contains(document.activeElement);
      senders = [$("settle-ask"), $("settle-all"), $("settle-again")];
      $("settle-questions").replaceChildren(...questions.map(drawQuestion));
      $("settle-alone").replaceChildren(...alone.map(drawAlone));
      $("settle-alone-part").hidden = alone.length === 0;
      // Without an id the server was not asked yet.
      $("settle-ask").hidden = !questions.some(({ answer }) => answer === "");
      $("settle-all").hidden = $("settle-all-help").hidden = $("settle-again").hidden = !questions.some(({ answer }) => answer !== "");
      // The control that was used may be gone, and the focus with it.
      if (inside && !$("settle").contains(document.activeElement)) $($("settle").hidden ? "plan-title" : "settle-title").focus({ preventScroll: true });
    }
    write("settle-state", questions.length ? openText(questions.length) : "No question is open.");
    drawState();
  }

  function drawState() {
    if (!shown) return;
    const { working, problem, done } = stateOf(shown.id);
    $("settle-working").hidden = working !== "" && step.shows;
    write("settle-working", working || done);
    write("settle-problem", problem);
    for (const button of senders) {
      if (working || step.busy(shown.id)) button.setAttribute("aria-disabled", "true"); // stays enabled for the focus
      else button.removeAttribute("aria-disabled");
    }
  }

  // drawField makes a field that keeps what is typed in drafts and in the storage of the tab.
  function drawField(id, title, value = "") {
    const session = shown.id;
    const { drafts } = stateOf(session);
    const label = make("label", title);
    const input = make("input");
    for (const [name, text] of [["type", "text"], ["autocomplete", "off"], ["maxlength", "500"]]) input.setAttribute(name, text);
    input.value = drafts.get(id) ?? value;
    input.addEventListener("input", () => {
      drafts.set(id, input.value);
      keepAnswers(session, drafts);
    });
    label.append(input);
    return { label, input };
  }

  function drawQuestion(one) {
    const { id, question, answer, reason } = one;
    const form = make("form");
    const card = make("fieldset");
    card.append(makeBold("legend", plainWords(question)));
    form.append(card);
    if (!id) return form; // nothing can be sent before the server was asked
    if (answer) card.append(makeBold("p", `Recommended: ${plainWords(answer)}`, "said"));
    if (reason) card.append(makeBold("p", `Why: ${plainWords(reason)}`, "said"));
    const { label, input } = drawField(id, answer ? "Another answer, if you want one" : "Your answer");
    const button = makeButton("Take this answer", withoutStars(plainWords(question)), "submit");
    senders.push(button);
    card.append(label, button);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const given = answerOf(one);
      if (given.answer === "") input.focus();
      else send(shown.id, [given], answering);
    });
    return form;
  }

  function drawAlone({ id, question, answer, reason }) {
    const state = stateOf(shown.id);
    const item = make("li");
    item.append(makeBold("p", plainWords(question), "who"), makeBold("p", plainWords(answer), "said"));
    if (reason) item.append(makeBold("p", `Why: ${plainWords(reason)}`, "said"));
    const name = withoutStars(plainWords(question));
    if (state.correcting !== id) {
      item.append(makeButton("Correct", name, "button", () => {
        state.correcting = id;
        draw();
        field?.focus();
      }));
      return item;
    }
    const form = make("form");
    const { label, input } = drawField(id, "What is right instead", answer);
    const button = makeButton("Send the correction", name, "submit");
    senders.push(button);
    const buttons = make("div", "", "buttons");
    buttons.append(button, makeButton("Cancel", name, "button", () => {
      state.drafts.delete(id);
      keepAnswers(shown.id, state.drafts);
      state.correcting = "";
      draw();
    }));
    form.append(label, buttons);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const own = input.value.trim();
      if (own === "" || own === answer) input.focus();
      else send(shown.id, [{ id, question, answer: own, reason: "" }], answering);
    });
    field = input;
    item.append(form);
    return item;
  }

  step.listen((id) => { if (isOpen(id)) drawState(); });
  $("settle-ask").addEventListener("click", () => ask(shown));
  $("settle-all").addEventListener("click", takeAll);
  $("settle-again").addEventListener("click", () => ask(shown, true));

  return { show, ask };
}
