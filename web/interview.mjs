// The interview in the page: the chat, a card for each open question, and the brief.
// Every button writes a normal message. It repeats the text that it accepts, because a
// decision needs a word-for-word quote of the person. Only "Confirm" and "Confirm all" have a call of their own, which
// writes that message without asking the model.
import { makeBold, withoutStars } from "./bold.mjs";
import { hasArrived, keepDraft, readDraft } from "./draft.mjs";
import { startNotes } from "./notes.mjs";
import { confirmAssumptions, sendMessage, sessionHash } from "./sessions.mjs";
import { noStep } from "./step.mjs";

export const answerTo = (question, text) => `${question.title}: ${text}`;
export const acceptAll = (questions) => ["Yes to all:", ...questions.map((q) => `- ${answerTo(q, q.recommended)}`)].join("\n");
const rightStart = "Yes, this assumption is right: ";
const wrongStart = "This assumption is not right: ";
export const confirmed = (assumption) => `${rightStart}${assumption}`;
export const corrected = (assumption) => `${wrongStart}${assumption}\nInstead: `;

// proposalParts is the one table from the parts of the proposal to plain words, in order.
// internal/session has the same keys, and plainwords_test.go compares them.
const proposalParts = {
  needs: "What it needs",
  success: "How success is measured",
  depends: "What it depends on",
  impact: "Impact on what exists",
  alternatives: "Rejected alternatives",
};

// The name of a part and ": " at the start of a line, also after the start of a message of
// Confirm or Correct, and after an opening quotation mark.
const partName = new RegExp(`(^(?:${rightStart}|${wrongStart})?|(?<![\\p{L}\\p{N}])["'“”„‘‚«])(${Object.keys(proposalParts).join("|")}): `, "gmu");

// plainWords returns a text as a person sees and hears it. What is stored and sent keeps the
// names, because the program finds the part of an assumption by them.
export const plainWords = (text) => text?.replace(partName, (_, before, part) => `${before}${proposalParts[part]}: `);

// sameSpaces makes texts equal that differ only in spaces, as session.SameText does.
const sameSpaces = (text) => text.trim().split(/\s+/).join(" ");

// assumptionNumber returns the number of the statement, such as S4, that an assumption of the brief has in the session.
// Only spaces do not count, as in session.SameText.
function assumptionNumber(assumption, statements) {
  return Object.values(statements ?? {}).find(({ kind, text, gone }) => kind === "assumption" && !gone && sameSpaces(text) === sameSpaces(assumption))?.id;
}

// choicesTitle stands above what Ideamill chose for small questions, in the brief and on the card of Quick start.
export const choicesTitle = "Small things that Ideamill chose. Say so if one is wrong.";

// smallChoices returns the texts of what Ideamill chose for small questions, by the rule of Session.SmallChoice. Nobody has to
// confirm them, so they do not stand among the assumptions.
export const smallChoices = ({ small_choices: choices, settled, statements, checks }) => Object.entries(choices ?? {})
  .filter(([id, text]) => {
    const { by, answer = "" } = settled?.[id] ?? {};
    return by === "ideamill" && answer.trim() !== "" && sameSpaces(text).startsWith(sameSpaces(answer)) && !checks?.[assumptionNumber(text, statements)];
  })
  .map(([, text]) => text);

// splitAssumptions parts the assumptions of a brief into {assumed, chosen}. choices is what smallChoices returns.
export function splitAssumptions(assumptions, choices = []) {
  const known = new Set(choices.map(sameSpaces));
  const isChoice = (text) => known.has(sameSpaces(text));
  return { assumed: (assumptions ?? []).filter((text) => !isChoice(text)), chosen: (assumptions ?? []).filter(isChoice) };
}

// unconfirmed returns the assumptions of the brief that neither the person nor the code has confirmed, each once.
// Small choices need no confirmation.
export const unconfirmed = (session) => [...new Set(splitAssumptions(session.brief?.assumptions, smallChoices(session)).assumed)]
  .filter((text) => text.trim() !== "" && session.checks?.[assumptionNumber(text, session.statements)]?.state !== "confirmed");

const sendKeys = "(Ctrl+Enter or Cmd+Enter sends it)";

let latest = null; // what the open session said last
let listener = () => {};

// onAnswer hands the open session to voice.mjs: {id, text, questions, fresh} with the newest
// answer, or null without a session. fresh is true once for each answer, when it arrives.
export function onAnswer(listen) {
  listener = listen;
  listen(latest);
}

let keepWords = () => {};

// fieldChanged keeps what stands in the message field. voice.mjs calls it, because a field that a script fills has no event.
export const fieldChanged = () => keepWords();

function handOver(session, fresh) {
  const text = session?.messages?.findLast(({ role }) => role === "ideamill")?.text ?? "";
  latest = session && { id: session.id, text, questions: session.questions ?? [], fresh: false };
  listener(latest && { ...latest, fresh });
}

const $ = (id) => document.getElementById(id);

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

function makeButton(text, type, action) {
  const button = make("button", text);
  button.setAttribute("type", type);
  if (action) button.addEventListener("click", action);
  return button;
}

// startInterview connects the controls. changed gets each session that a round returns
// while that session is open. step is the line of step.mjs. The result's show draws a session, or puts it away for null.
export function startInterview(changed, step = noStep) {
  const talks = new Map(); // id -> what the page knows of a session beyond the server
  let shown = null;
  let cards = []; // {question, input} of each card in the page
  const drawn = {}; // what each area shows, to leave it alone while nothing changes

  function talkOf(id) {
    // message is the one on its way or failed: {text, composed, question, own}, or
    // {notes, deliver} for the form of notes.mjs: its name, and the call that sends it, or {confirms, deliver} for
    // assumptions that the model is not asked about: their texts, and the call
    // sending is the one of draft.mjs, and refused says that problem is only about a step that has to end first.
    if (!talks.has(id)) {
      const { text, sending } = readDraft(id);
      talks.set(id, { draft: text, sending, message: null, working: false, problem: "", refused: false });
    }
    return talks.get(id);
  }

  // keep stores the unsent words of a session. Without a text it takes them from the field.
  function keep(id, text = $("message").value) {
    keepDraft(id, { text, sending: talkOf(id).sending });
  }

  // send runs one round. The person may open another session meanwhile.
  async function send(message) {
    const { id } = shown;
    const talk = talkOf(id);
    if (talk.working || step.busy(id)) return;
    Object.assign(talk, { message, working: true, problem: "", refused: false });
    if (message.composed) {
      talk.sending = { text: message.text, after: shown.messages?.length ?? 0 };
      keep(id);
    }
    $("news").textContent = "";
    const ended = step.begin(id, message.confirms ? "" : "interview"); // confirming has no name in the server either
    drawState();
    let session;
    try {
      session = await (message.deliver ? message.deliver(id) : sendMessage(id, message.text));
    } catch (error) {
      // Every refusal because of a running step starts with this word, and no other error with the status 409 here does.
      Object.assign(talk, { working: false, problem: error.message, refused: error.status === 409 && error.message.startsWith("Wait ") });
      ended(error);
      if (shown?.id === id) drawState();
      return;
    }
    talk.working = false;
    const open = shown?.id === id;
    if (message.composed) {
      const rest = withoutSent(open ? $("message").value : talk.draft, message.text);
      if (open) $("message").value = rest;
      else talk.draft = rest;
      talk.sending = null;
      keep(id, rest);
    }
    ended();
    if (open) {
      const inside = inCards(document.activeElement);
      changed(session);
      if (message.confirms) $("news").textContent = confirmedText(message.confirms.length); // there is no new answer to read
      else announce(session);
      // The control that was used may be gone, and the focus with it.
      if (inside && !inCards(document.activeElement)) $(message.confirms ? "brief-title" : "chat-title").focus({ preventScroll: true });
    }
    if (message.notes) notes.forget(id);
    talk.message = null;
    if (shown?.id === id) drawState();
  }

  const inCards = (element) => ["questions", "brief", "accept-all", "notes-form"].some((area) => !$(area).hidden && $(area).contains(element));

  function announce(session) {
    const answer = session.messages.at(-1);
    const count = session.questions.length;
    const open = count === 0 ? "" : count === 1 ? "\n1 question is open." : `\n${count} questions are open.`;
    $("news").textContent = `Ideamill: ${withoutStars(plainWords(answer.text))}${open}`;
    $("messages").lastElementChild?.scrollIntoView({ block: "start" });
    handOver(session, true);
  }

  const confirmedText = (count) => (count === 1 ? "1 assumption is a decision now." : `${count} assumptions are decisions now.`);

  // confirmThem makes decisions of assumptions. One that has no number in the session goes to the interview as a message.
  function confirmThem(assumptions) {
    const numbers = [...new Set(assumptions.map((text) => assumptionNumber(text, shown.statements)))];
    if (numbers.includes(undefined)) send({ text: confirmed(assumptions[0]) });
    else send({ confirms: assumptions, deliver: (id) => confirmAssumptions(id, numbers) });
  }

  // unsent returns the answers typed into cards that nobody sent.
  function unsent(message) {
    return cards
      .filter(({ question, input }) => input.value.trim() !== "" && !(message?.question === question.id && message.own === input.value.trim()))
      .map(({ question, input }) => answerTo(question, input.value.trim()));
  }

  const joined = (draft, more) => [draft, ...more].filter((text) => text.trim() !== "").join("\n");

  function show(session) {
    if (session?.id !== shown?.id) {
      if (shown) {
        const talk = talkOf(shown.id);
        talk.draft = joined($("message").value, unsent(talk.message));
        keep(shown.id, talk.draft);
      }
      cards = [];
      delete drawn.questions;
      $("message").value = session ? talkOf(session.id).draft : "";
      $("news").textContent = "";
    }
    shown = session;
    notes.show(session?.id ?? null);
    handOver(session, false);
    if (!session) return;
    const { messages = [], questions = [], brief = {} } = session;
    takeOutArrived(session);
    const starts = Object.values(session.start ?? {}); // one at most
    $("start").hidden = starts.length === 0;
    if (starts.length) draw("start-view", starts, drawStart);
    const label = messages.length ? "Your message" : starts.length ? "What do you say to this proposal?" : "What do you want to build?";
    $("message-label").textContent = `${label} ${sendKeys}`;
    draw("messages", messages, drawMessage);
    $("notes-form").hidden = messages.length > 0;
    if (JSON.stringify(questions) !== drawn.questions) {
      // Cards that go away hand over what was typed into them.
      $("message").value = joined($("message").value, unsent(talkOf(session.id).message));
      cards = [];
    }
    draw("questions", questions, drawCard);
    $("accept-all").hidden = questions.length === 0;
    const choices = smallChoices(session);
    const numbered = [...new Set(splitAssumptions(brief.assumptions, choices).assumed)].filter((text) => assumptionNumber(text, session.statements));
    draw("brief", briefParts(brief, session.point_notes, choices).map((part) => (part.assumptions ? { ...part, numbered } : part)), drawPart);
    const missing = missingParts(session.proposal);
    draw("missing-parts", missing, (name) => make("li", name));
    $("missing").hidden = missing.length === 0;
    keep(session.id);
    drawState();
  }

  // takeOutArrived empties the field of words that reached the interview although this page got no answer for them, because
  // it was loaded again or lost the connection.
  function takeOutArrived({ id, messages }) {
    const talk = talkOf(id);
    if (talk.working || !hasArrived(talk.sending, messages)) return;
    $("message").value = withoutSent($("message").value, talk.sending.text);
    talk.sending = null;
    if (talk.message?.composed) Object.assign(talk, { message: null, problem: "", refused: false });
  }

  function draw(area, list, drawOne) {
    const key = JSON.stringify(list);
    if (drawn[area] === key) return;
    drawn[area] = key;
    $(area).replaceChildren(...list.map(drawOne));
  }

  // drawState shows whether the model works, and what failed. The controls stay enabled
  // for the focus; send does nothing while a round runs.
  function drawState() {
    const talk = talkOf(shown.id);
    if (talk.refused && !step.waits(shown.id)) Object.assign(talk, { problem: "", refused: false });
    const { message, working, problem } = talk;
    const busy = working || step.busy(shown.id);
    $("working").hidden = working && step.shows;
    $("working").textContent = !working ? "" : message.confirms ? "Ideamill is noting what you confirmed."
      : "Ideamill is working on an answer. This can take a few minutes.";
    $("failure").textContent = problem;
    // A composed message still stands in its field.
    $("unsent").textContent = !message || message.composed ? "" : message.notes ? `Your notes: ${message.notes}`
      : message.confirms ? `Not confirmed yet: ${message.confirms.map(plainWords).join("\n")}` : `Your message: ${plainWords(message.text)}`;
    $("unsent").hidden = !message || message.composed;
    // A message that is not in the field can only be sent again here, also when its error is over.
    $("try-again").hidden = problem === "" && (working || !message || Boolean(message.composed));
    const senders = [$("accept-all"), $("try-again"), ...[$("message-form"), $("notes-form"), $("questions"), $("brief")].flatMap(sendButtons)];
    for (const button of senders) {
      if (busy) button.setAttribute("aria-disabled", "true");
      else button.removeAttribute("aria-disabled");
    }
  }

  // drawStart shows the proposal. It is no message, because the person did not say it.
  function drawStart({ session, title, reason, use, sources }) {
    const part = make("div");
    const list = make("ul");
    list.append(...sources.map(({ id, text }) => make("li", text ? `${id}: ${text}` : id, "said")));
    const from = make("a", "Open the session that it comes from");
    from.href = sessionHash(session);
    part.append(
      make("h4", title), make("p", `Why: ${reason}`, "said"), make("p", `Use: ${use}`, "said"),
      make("p", "It rests on", "who"), list, from,
    );
    return part;
  }

  function drawMessage({ role, text }) {
    const item = make("li", "", role === "person" ? "person" : "ideamill");
    // What the person wrote stays as it is, with its stars.
    const said = role === "person" ? make : makeBold;
    item.append(make("p", role === "person" ? "You" : "Ideamill", "who"), said("p", plainWords(text), "said"));
    return item;
  }

  function drawCard(question) {
    const form = make("form");
    const card = make("fieldset");
    const label = make("label", "Your own answer");
    const input = make("input");
    for (const [name, value] of [["type", "text"], ["required", ""], ["autocomplete", "off"]]) input.setAttribute(name, value);
    label.append(input);
    const buttons = make("div", "", "buttons");
    buttons.append(
      makeButton("Take the recommendation", "button", () => send({ text: answerTo(question, question.recommended) })),
      makeButton("Send my answer", "submit"),
    );
    card.append(
      makeBold("legend", plainWords(question.title)), makeBold("p", plainWords(question.text), "said"),
      makeBold("p", `Recommended: ${plainWords(question.recommended)}`, "said"), label, buttons,
    );
    form.append(card);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const own = input.value.trim();
      if (own === "") input.focus();
      else send({ text: answerTo(question, own), question: question.id, own });
    });
    cards.push({ question, input });
    return form;
  }

  function drawPart({ title, text, items, assumptions, choices, numbered }) {
    const part = make("section");
    part.append(make("h4", title));
    if (items?.length) {
      const list = make("ul");
      list.append(...items.map((item) => (assumptions || choices ? drawAssumption(item, choices) : makeBold("li", plainWords(item), "said"))));
      part.append(list);
      if (numbered?.length > 1) {
        const all = make("div", "", "buttons");
        all.append(makeButton("Confirm all", "button", () => confirmThem(numbered)));
        all.lastElementChild.setAttribute("aria-label", "Confirm all assumptions");
        part.append(all);
      }
    } else {
      part.append(makeBold("p", plainWords(text) || "Nothing yet.", text ? "said" : "empty"));
    }
    return part;
  }

  // drawAssumption draws a small choice without "Confirm", because there is nothing to confirm.
  function drawAssumption(assumption, isChoice = false) {
    const item = make("li");
    const buttons = make("div", "", "buttons");
    const confirm = makeButton("Confirm", "button", () => confirmThem([assumption]));
    const correct = makeButton("Correct", "button", () => {
      // The person ends the message, so it goes into the field and not to the server.
      const start = corrected(assumption);
      const field = $("message");
      if (!field.value.includes(start)) field.value = joined(field.value, [start]);
      fieldChanged();
      field.focus();
    });
    confirm.setAttribute("aria-label", `Confirm: ${withoutStars(plainWords(assumption))}`);
    correct.setAttribute("aria-label", `Correct: ${withoutStars(plainWords(assumption))}`);
    correct.dataset.local = "yes"; // works during a round too
    buttons.append(...(isChoice ? [correct] : [confirm, correct]));
    item.append(makeBold("p", plainWords(assumption), "said"), buttons);
    return item;
  }

  const notes = startNotes(send);

  keepWords = () => { if (shown) keep(shown.id); };
  $("message").addEventListener("input", fieldChanged);
  step.listen(() => { if (shown) drawState(); });
  $("message-form").addEventListener("submit", (event) => {
    event.preventDefault();
    const text = $("message").value.trim();
    if (text === "") $("message").focus();
    else send({ text, composed: true });
  });
  $("message").addEventListener("keydown", (event) => {
    // While letters are composed, as in Japanese, Enter belongs to them. AltGr counts as Ctrl and Alt.
    if (event.key !== "Enter" || !(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey || event.isComposing) return;
    event.preventDefault();
    if (!event.repeat) $("message-form").requestSubmit(); // a held key sends once
  });
  $("accept-all").addEventListener("click", () => send({ text: acceptAll(shown.questions) }));
  $("try-again").addEventListener("click", () => {
    const { message } = talkOf(shown.id);
    if (step.busy(shown.id)) return;
    // This button goes away now, so the focus moves on.
    $(message.composed ? "message" : "chat-title").focus();
    // The person may have changed the notes or the text in the field after the failure.
    if (message.notes && !$("notes-form").hidden) {
      notes.start();
      return;
    }
    send(message.composed ? { ...message, text: $("message").value.trim() || message.text } : message);
  });

  return { show };
}

// withoutSent takes the sent text out of a draft and keeps what was typed below it.
// A draft that was changed otherwise stays as it is.
function withoutSent(draft, sent) {
  const text = draft.trim();
  if (text === sent) return "";
  return text.startsWith(`${sent}\n`) ? text.slice(sent.length).trim() : draft;
}

// sendButtons returns the buttons below element that write to the server.
function sendButtons(element) {
  return [...element.children].flatMap((child) => {
    if (child.tagName?.toLowerCase() !== "button") return sendButtons(child);
    return child.dataset.local ? [] : [child];
  });
}

// wordsIn is the same for texts that differ only in case, spaces and signs.
export const wordsIn = (text) => text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ").trim();

// pointTitle says what an open point is about, or "" if nobody knows. notes is point_notes of the session.
export function pointTitle(text, notes) {
  const note = Object.values(notes ?? {}).find((one) => wordsIn(one.text) === wordsIn(text));
  return plainWords(note?.title ?? "").trim().replace(/[\s.:]+$/, "");
}

// titledPoint puts the title before the text, unless the text begins with it.
export function titledPoint(title, text) {
  if (!title || `${wordsIn(text)} `.startsWith(`${wordsIn(title)} `)) return text;
  return `${title}${/[?!]$/.test(title) ? "" : ":"} ${text}`;
}

// openPointMark starts a risk that is an open point. internal/session writes it.
const openPointMark = "Open point: ";

// missingParts names the parts without an entry, by the rule of Session.MissingProposal. "There is
// none" is an entry. Without a proposal nothing is known, so nothing is named.
export function missingParts(proposal) {
  if (!proposal) return [];
  return Object.entries(proposalParts)
    .filter(([key]) => !proposal[key]?.some(({ text }) => text.trim() !== ""))
    .map(([, name]) => name);
}

// briefParts lists what the brief shows, in order. A part has a text or items. more has point_notes of the session, which is a
// map, and what smallChoices returns, which is a list. Each can be missing, and the order does not count.
export function briefParts(brief, ...more) {
  const choices = more.find(Array.isArray) ?? [];
  const notes = more.find((one) => !Array.isArray(one)) ?? {};
  const { assumed, chosen } = splitAssumptions(brief.assumptions, choices);
  const isOpen = (risk) => risk.startsWith(openPointMark);
  const open = brief.risks?.filter(isOpen).map((risk) => risk.slice(openPointMark.length)) ?? [];
  return [
    { title: "Problem", text: brief.problem },
    { title: "Users", text: brief.users },
    { title: "Outcome", text: brief.outcome },
    { title: "Scope", items: brief.in_scope },
    { title: "Not in scope", items: brief.out_of_scope },
    { title: "Decisions", items: brief.decisions?.map(({ what, why }) => (why ? `${what}\nWhy: ${why}` : what)) },
    { title: "Assumptions", items: assumed, assumptions: true },
    ...(chosen.length ? [{ title: choicesTitle, items: chosen, choices: true }] : []),
    ...(open.length ? [{ title: "Open points", items: open.map((text) => titledPoint(pointTitle(text, notes), text)) }] : []),
    { title: "Risks", items: brief.risks?.filter((risk) => !isOpen(risk)) },
  ];
}
