// How good the specification is: the score, the points of each category and why points are lost. The server computes all
// of it and puts the worst reason first; the page only shows it.
import { plainWords } from "./interview.mjs";
import { readQuality, sessionHash } from "./sessions.mjs";

// nameOf writes a word of the server for people: "intent" becomes "Intent".
export const nameOf = (word) => String(word).charAt(0).toUpperCase() + String(word).slice(1).replaceAll("_", " ");

const points = (n) => `${n} ${n === 1 ? "point" : "points"}`;

export function scoreText({ score, threshold, failed }) {
  const enough = score >= threshold ? `at least the ${threshold} that a good specification has` : `below the ${threshold} that a good specification has`;
  const checks = failed.length ? ` ${failed.length} mandatory ${failed.length === 1 ? "check" : "checks"} failed.` : "";
  return `${score} of 100 points, ${enough}.${checks}`;
}

export const categoryText = ({ name, points: got, of, counted }) =>
  `${nameOf(name)}: ${counted ? `${got} of ${of}` : "not counted, because the idea has no repo"}`;

export const lostText = (lost) => (lost ? `${points(lost)} lost` : "no further points lost");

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

const hasSpec = (session) => Boolean(session?.plan) && Object.keys(session.specs ?? {}).length > 0;

// signatureOf has all that the score is made from. Of a repo that was read the time is enough.
const signatureOf = ({ id, stage, repo, repos, code, brief, questions, proposal, plan, specs, design_code: designCode, statements, checks, issues, doubles, reviews }) =>
  JSON.stringify([
    id, stage, repo, Object.entries(repos ?? {}).map(([name, { read }]) => [name, read]), code, brief, questions, proposal, plan, specs,
    designCode, statements, checks, issues, doubles, reviews,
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

// startQuality returns show, which draws a session, or puts it away for null.
export function startQuality() {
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
      load(session.id);
    }
  }

  function clear() {
    turn++;
    shown = seen = "";
    $("quality").hidden = true;
  }

  async function load(id) {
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
    const checks = report?.checks ?? [];
    $("quality-checks").replaceChildren(...checks.map((check) => drawCheck(id, check)));
    $("quality-checks").hidden = !checks.length;
    $("quality-categories").replaceChildren(...(report?.categories ?? []).map((one) => make("li", categoryText(one))));
    $("quality-categories").hidden = !report;
    $("quality-findings").replaceChildren(...(report?.findings ?? []).map(drawFinding));
    $("quality-findings").hidden = !report?.findings.length;
  }

  function drawCheck(id, { name, text, ok, reasons }) {
    const item = make("li");
    item.append(make("strong", ok ? "Yes" : "No", ok ? "" : "blocker"), ": ");
    if (ok) {
      item.append(makeLink(id, sectionOf(name), text));
      return item;
    }
    const list = make("ul");
    list.append(...reasons.map((reason) => {
      const line = make("li");
      line.append(makeLink(id, sectionOf(name, reason.place), reason.place), `: ${plainWords(reason.text)}`);
      return line;
    }));
    item.append(text, list);
    return item;
  }

  // makeLink scrolls to a title. Its address is the one of the open session and not the id of the title, because the
  // part behind the # opens sessions.
  function makeLink(id, title, text) {
    const link = make("a", text);
    link.setAttribute("href", sessionHash(id));
    link.addEventListener("click", (event) => {
      event.preventDefault();
      $(title).scrollIntoView();
      $(title).focus({ preventScroll: true });
    });
    return link;
  }

  function drawFinding({ category, severity, place, evidence, wrong, write: instead, lost }) {
    const item = make("li");
    item.append(
      make("strong", nameOf(severity), severity === "blocker" ? "blocker" : ""), ` in ${nameOf(category)}, ${place}: ${lostText(lost)}`,
      make("p", plainWords(wrong)), make("p", `Evidence: ${plainWords(evidence)}`), make("p", `Write instead: ${plainWords(instead)}`),
    );
    return item;
  }

  return { show };
}
