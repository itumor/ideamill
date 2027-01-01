// "Your decisions" on the card of a Quick start: each open question once with the recommended answer, the assumptions that need
// a yes, and one button that accepts all of it. The list comes from the server, which also decides what belongs to it.
import { plainWords, titledPoint } from "./interview.mjs";
import { make } from "./planchanges.mjs";
import { quickHash } from "./quick.mjs";

// What the chat shows in place of a message, as in internal/server/decisions.go.
export const acceptText = "Accept all recommendations";
export const improveText = "Improve again";

const count = (n, one, more) => `${n} ${n === 1 ? one : more}`;
const whyMark = " Why: "; // internal/interview puts it between an assumption and its reason

// acceptedBy returns how many decisions the button settles. A question without a recommendation is not among them.
export const acceptedBy = ({ questions, assumptions }) => questions.filter(({ answer }) => answer).length + assumptions.length;

// lackText says in numbers why no ticket can be built: {decisions, points, others}. It is "" if nothing is missing.
export function lackText({ decisions = 0, points = 0, others = 0 } = {}) {
  if (decisions) return count(decisions, "decision is open", "decisions are open");
  const missing = [
    points ? count(points, "point", "points") : "",
    others ? count(others, points ? "other thing" : "thing", points ? "other things" : "things") : "",
  ].filter(Boolean);
  if (!missing.length) return "";
  return `no decision is open, but ${missing.join(" and ")} ${points + others === 1 ? "is" : "are"} missing`;
}

// withLack adds the numbers of the view to what readMissing of release.mjs returned, so that the card and the offer to build
// name no reason of the gate. Without a view, or if it counts nothing, all stays as it is.
export const withLack = (missing, view) =>
  (missing && !missing.unread && lackText(view?.lacking) ? { ...missing, lack: view.lacking } : missing);

// refusedText is all that the chat says when the tickets are not given because the specification is not ready.
export const refusedText = (lack) => `Nothing was given to Proofmill yet: ${lackText(lack)}.`;

// groupsOf returns {title, questions} for the questions of the view, those that only a person decides first.
export const groupsOf = ({ questions }) => [
  { title: "Only you can decide this", questions: questions.filter((one) => one.only_you) },
  { title: "Other questions", questions: questions.filter((one) => !one.only_you) },
].filter((group) => group.questions.length);

// bodyOf is exactly what the card shows, as the server sent it.
export const bodyOf = ({ plan_sha256, spec_sha256, questions, assumptions }) => ({ plan_sha256, spec_sha256, questions, assumptions });

// aboutText says how to settle the decisions.
export function aboutText(view) {
  const left = view.questions.filter(({ answer }) => !answer).length;
  return [
    "You can also answer in the message field, one or all, in your own words.",
    left ? `${count(left, "question has", "questions have")} no recommendation and ${left === 1 ? "needs" : "need"} a message.` : "",
  ].filter(Boolean).join(" ");
}

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text;
}

function drawQuestion({ title, question, answer, reason }) {
  const item = make("li", title ? titledPoint(title, plainWords(question)) : plainWords(question));
  item.append(make("p", answer ? `Recommended: ${plainWords(answer)}` : "There is no recommendation. Answer it in a message."));
  if (answer && reason) item.append(make("small", `Why: ${plainWords(reason)}`));
  return item;
}

function drawAssumption({ text }) {
  const [what, ...why] = text.split(whyMark);
  const item = make("li", plainWords(what));
  if (why.length) item.append(make("small", ` Why: ${why.join(whyMark)}`));
  return item;
}

// focusDecisions brings the part into view and puts the focus on its title.
export function focusDecisions() {
  const title = $("decisions-title");
  title.scrollIntoView?.({ block: "start" });
  title.focus({ preventScroll: true });
}

// wayOut returns what stands behind refusedText: a link to the decisions, or the button that improves again. id is the one of the session.
export function wayOut(id, lack, improve) {
  if (!lack.decisions) {
    const button = make("button", improveText);
    button.setAttribute("type", "button");
    button.addEventListener("click", improve);
    return button;
  }
  const link = make("a", "Go to “Your decisions”");
  link.setAttribute("href", quickHash(id)); // what stands behind the # opens chats, so it is not the id of the title
  link.addEventListener("click", (event) => {
    event.preventDefault();
    focusDecisions();
  });
  return link;
}

// startDecisions returns the part for roadmappage.mjs. accept(id, view, words) sends the view and goes on with the run in the
// chat; reload(id) reads the card again; announce gives a sentence to screen readers.
export function startDecisions({ accept, reload, announce }) {
  let shown = null; // {id, view} of the card
  let drawn = "";
  let problem = ""; // why the last press did nothing; it belongs to the chat with the id of
  let of = "";
  let working = false;

  // show draws the view, or puts the part away for null, as for a server that sends none.
  function show(id, view) {
    if (id !== of) [problem, of] = ["", id];
    shown = view ? { id, view } : null;
    draw();
  }

  function draw() {
    const view = shown?.view;
    const open = view ? view.questions.length + view.assumptions.length : 0;
    const lack = view?.lacking ?? {};
    const improves = Boolean(view) && !open && Boolean(lack.points || lack.others);
    const focused = document.activeElement;
    $("decisions").hidden = !open;
    $("decisions-improve").hidden = !improves;
    write("decisions-problem", problem);
    const n = open ? acceptedBy(view) : 0;
    $("decisions-accept").hidden = !n;
    write("decisions-accept", n ? `${acceptText} (${n})` : acceptText);
    for (const id of ["decisions-accept", "decisions-again"]) {
      if (working) $(id).setAttribute("aria-disabled", "true");
      else $(id).removeAttribute("aria-disabled");
    }
    write("decisions-about", open ? aboutText(view) : "");
    const now = JSON.stringify(open ? bodyOf(view) : null);
    if (now !== drawn) {
      drawn = now;
      $("decisions-list").replaceChildren(...(open ? parts(view) : []));
    }
    // A control that is hidden loses the focus.
    if (focused === $("decisions-accept") && !n) (open ? $("decisions-title") : $("roadmap-title")).focus();
  }

  function parts(view) {
    const part = (title, items) => {
      const list = make("ul");
      list.append(...items);
      return [make("h5", title), list];
    };
    return [
      ...groupsOf(view).flatMap(({ title, questions }) => part(title, questions.map(drawQuestion))),
      ...(view.assumptions.length ? part("Ideamill assumed this and needs your yes", view.assumptions.map(drawAssumption)) : []),
    ];
  }

  // press sends exactly what the card shows. After a refusal the card is read again, because it can be another one now.
  async function press(words) {
    if (!shown || working) return;
    const { id, view } = shown;
    [working, problem] = [true, ""];
    draw();
    try {
      await accept(id, bodyOf(view), words);
    } catch (error) {
      await reload(id);
      if (of === id) problem = error.message;
    }
    working = false;
    draw();
    if (problem) announce(problem);
  }

  const improve = () => press(improveText);
  $("decisions-accept").addEventListener("click", () => press(acceptText));
  $("decisions-again").addEventListener("click", improve);

  return { show, improve };
}
