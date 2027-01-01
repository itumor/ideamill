// How good the specification is: the score, the points of each category and why points are lost. The server computes all
// of it and puts the worst reason first; the page only shows it.
import { plainWords } from "./interview.mjs";
import { readQuality, readSession, reviewSpec, sessionHash } from "./sessions.mjs";
import { openQuestions } from "./settle.mjs";
import { noStep } from "./step.mjs";

// nameOf writes a word of the server for people: "intent" becomes "Intent".
export const nameOf = (word) => String(word).charAt(0).toUpperCase() + String(word).slice(1).replaceAll("_", " ");

const points = (n) => `${n} ${n === 1 ? "point" : "points"}`;

export function scoreText({ score, threshold, failed }) {
  const enough = score >= threshold ? `at least the ${threshold} that a good specification has` : `below the ${threshold} that a good specification has`;
  const checks = failed.length ? ` ${failed.length} mandatory ${failed.length === 1 ? "check" : "checks"} failed.` : "";
  return `${score} of 100 points, ${enough}.${checks}`;
}

// categoryText gets the repo of the session too. If there is one and the server does not count it, Ideamill has just created it.
export const categoryText = ({ name, points: got, of, counted }, repo = "") => {
  const why = repo ? `Ideamill has just created the repo ${repo}` : "the idea has no repo";
  return `${nameOf(name)}: ${counted ? `${got} of ${of}` : `not counted, because ${why}`}`;
};

export const lostText = (lost) => (lost ? `${points(lost)} lost` : "no further points lost");

// costText says what a finding costs. One that waits costs nothing, because the open question costs the points.
export const costText = ({ lost, waits }) => (waits ? "waits for an answer, and only the open question costs points" : lostText(lost));

// sections has the title to go to for each mandatory check. One that this page does not know leads to the findings.
const sections = {
  specification: "writespec-title", requirements: "requirements-title", scenarios: "requirements-title", success: "brief-title",
  open: "plan-title", assumptions: "brief-title", trace: "trace-title", plan: "plan-title", files: "requirements-title",
};

// sectionOf returns the id of the title above the place. An open question can stand in the interview, in the brief or in a ticket.
export function sectionOf(check, place = "") {
  if (check === "open" && place === "Interview") return "chat-title";
  if (check === "open" && place === "Brief") return "brief-title";
  return Object.hasOwn(sections, check) ? sections[check] : "quality-title";
}

// placeOf returns the id of the title where the person can do something about the reason. A question that stands under
// "Still to decide" is answered there.
export function placeOf(session, check, { place, text }) {
  const there = check === "open" && openQuestions(session).some((one) => one.tickets.includes(place) || one.texts.some((words) => text.includes(words.trim())));
  return there ? "settle-title" : sectionOf(check, place);
}

// requirementAt returns the id of the title of the requirement or scenario with this number, or null if the page has none.
function requirementAt(number) {
  const id = `requirement-${number}-title`;
  return $(id) ? id : null;
}

// outdatedText stands beside the score and beside the approval while the specification is another one than the reviewed.
export const outdatedText = "The last review was for an older text. Review it again before you trust these points.";

const hasSpec = (session) => Boolean(session?.plan) && Object.keys(session.specs ?? {}).length > 0;

// signatureOf has all that the score and the checks are made from. Of a repo that was read the time is enough.
export const signatureOf = ({
  id, stage, repo, repos, code, brief, questions, proposal, plan, specs, design_code: designCode, statements, checks, issues, doubles, reviews,
  revisions, no_requirement: noRequirement, same_questions: sameQuestions, details,
}) =>
  JSON.stringify([
    id, stage, repo, Object.entries(repos ?? {}).map(([name, { read }]) => [name, read]), code, brief, questions, proposal, plan, specs,
    designCode, statements, checks, issues, doubles, reviews, noRequirement, sameQuestions, details,
    Object.values(revisions ?? {}).map(({ time, asked }) => [time, asked]),
  ]);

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

// makeLink scrolls to a title. Its address is the one of the open session and not the id of the title, because the
// part behind the # opens sessions. title is that id, or a function that returns it when the link is used. What is folded
// around the title opens.
export function makeLink(id, title, text) {
  const link = make("a", text);
  link.setAttribute("href", sessionHash(id));
  link.addEventListener("click", (event) => {
    event.preventDefault();
    const target = $(typeof title === "function" ? title() : title);
    for (let around = target; around; around = around.parentElement) if (around.tagName === "DETAILS") around.open = true;
    target.scrollIntoView();
    target.focus({ preventScroll: true });
  });
  return link;
}

// startQuality returns show, which draws a session, or puts it away for null. changed gets the session after a review that
// the person asked for here; without it only this part draws it. step is the line of step.mjs.
export function startQuality(changed, step = noStep) {
  const reviewing = new Set(); // ids of the sessions whose review runs
  let shown = ""; // id of the session
  let seen = ""; // signature of what was asked for last
  let turn = 0; // counts the questions, so that a slow old answer does not win

  function show(session) {
    if (!hasSpec(session)) {
      clear();
      return;
    }
    if (session.id !== shown) clear(); // what stands there belongs to another session
    shown = session.id;
    const signature = signatureOf(session);
    if (signature !== seen) {
      seen = signature;
      load(session);
    }
  }

  function clear() {
    turn++;
    shown = seen = "";
    $("quality").hidden = true;
    drawOutdated(null);
  }

  // drawOutdated shows the notice and its button, or puts both away if the review is about the present text.
  function drawOutdated(id, report) {
    const outdated = Boolean(report?.review_outdated);
    const button = $("quality-review");
    if (!outdated && !button.hidden && document.activeElement === button) $("quality-title").focus(); // or the focus is lost
    write("quality-outdated", outdated ? outdatedText : "");
    write("quality-approval", outdated ? outdatedText : "");
    $("quality-approval").hidden = !outdated;
    button.hidden = !outdated;
    button.onclick = outdated ? () => review(id, report.plan_sha256) : null;
    drawReviewing(id, outdated);
  }

  // The button stays enabled for the focus; it does nothing while a review runs.
  function drawReviewing(id, outdated = true) {
    const running = outdated && reviewing.has(id);
    $("quality-reviewing").hidden = running && step.shows;
    write("quality-reviewing", running ? "The model reviews the specification. This can take minutes." : "");
    if (running || (outdated && step.busy(id))) $("quality-review").setAttribute("aria-disabled", "true");
    else if (outdated) $("quality-review").removeAttribute("aria-disabled");
  }

  // review runs the review alone. The person may open another session meanwhile, and then nothing is shown.
  async function review(id, hash) {
    if (id !== shown || reviewing.has(id) || step.busy(id)) return;
    reviewing.add(id);
    const ended = step.begin(id, "review");
    let failure = null;
    write("quality-problem", "");
    drawReviewing(id);
    let session = null;
    let problem = "";
    try {
      await reviewSpec(id, hash);
      session = await readSession(id);
    } catch (error) {
      failure = error;
      problem = error.message;
    }
    reviewing.delete(id);
    ended(failure);
    if (id !== shown) return;
    drawReviewing(id, !$("quality-review").hidden);
    if (problem) write("quality-problem", problem);
    else (changed ?? show)(session);
  }

  async function load(session) {
    const { id } = session;
    const mine = ++turn;
    let report = null;
    let problem = "";
    try {
      report = await readQuality(id);
    } catch (error) {
      if (mine !== turn) return;
      seen = ""; // the next change of the page asks again
      if (error.status !== 404) problem = error.message; // 404: the specification belongs to an older plan
    }
    if (mine !== turn) return;
    $("quality").hidden = !report && !problem;
    write("quality-problem", problem);
    write("quality-state", report ? scoreText(report) : "");
    drawOutdated(id, report);
    const checks = report?.checks ?? [];
    $("quality-checks").replaceChildren(...checks.map((check) => drawCheck(session, check)));
    $("quality-checks").hidden = !checks.length;
    $("quality-categories").replaceChildren(...(report?.categories ?? []).map((one) => make("li", categoryText(one, session.repo))));
    $("quality-categories").hidden = !report;
    $("quality-findings").replaceChildren(...(report?.findings ?? []).map(drawFinding));
    $("quality-findings").hidden = !report?.findings.length;
  }

  function drawCheck(session, { name, text, ok, reasons }) {
    const item = make("li");
    item.append(make("strong", ok ? "Yes" : "No", ok ? "" : "blocker"), ": ");
    if (ok) {
      item.append(makeLink(session.id, sectionOf(name), text));
      return item;
    }
    const list = make("ul");
    list.append(...reasons.map((reason) => {
      const line = make("li");
      const title = placeOf(session, name, reason);
      // The requirement itself, because it can be many screens below the heading of them all.
      const target = title === "requirements-title" ? () => requirementAt(reason.place) ?? title : title;
      line.append(makeLink(session.id, target, reason.place), `: ${plainWords(reason.text)}`);
      return line;
    }));
    item.append(text, list);
    return item;
  }

  function drawFinding({ category, severity, place, evidence, wrong, write: instead, lost, waits }) {
    const item = make("li");
    item.append(
      make("strong", nameOf(severity), severity === "blocker" ? "blocker" : ""), ` in ${nameOf(category)}, ${place}: ${costText({ lost, waits })}`,
      make("p", plainWords(wrong)), make("p", `Evidence: ${plainWords(evidence)}`), make("p", `Write instead: ${plainWords(instead)}`),
    );
    return item;
  }

  step.listen((id) => { if (id === shown) drawReviewing(id, !$("quality-review").hidden); });

  return { show };
}
