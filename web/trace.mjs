// What is missing between the statements of the person and the tests. The server compares; the page shows how many
// statements are covered and what to do about each gap. A plan without a specification has nothing to compare.
import { readTrace } from "./sessions.mjs";

const kinds = {
  not_specified: "No requirement", not_built: "No ticket", not_tested: "No test", without_source: "No source",
  unknown: "Leads to nothing", double: "Double", not_published: "No issue",
};

// kindText names a kind, also one that a later server has and this page does not know.
export const kindText = (kind) => (Object.hasOwn(kinds, kind) ? kinds[kind] : String(kind).replaceAll("_", " "));

export function coverageText({ needed, covered }) {
  if (!needed) return "The brief has no confirmed statement that needs a requirement.";
  return `${covered} of ${needed} confirmed ${needed === 1 ? "statement leads" : "statements lead"} to a ticket and a test.`;
}

export function gapsText(gaps) {
  if (!gaps.length) return "Nothing is missing, double or left alone.";
  const critical = gaps.filter((gap) => gap.critical).length;
  return `${gaps.length} ${gaps.length === 1 ? "gap" : "gaps"}, ${critical || "none"} of them critical.`;
}

const hasSpec = (session) => Boolean(session?.plan) && Object.keys(session.specs ?? {}).length > 0;

// signatureOf has all that the trace is made from.
const signatureOf = ({ id, stage, repo, plan, specs, statements, issues, doubles, no_requirement: noRequirement, details }) =>
  JSON.stringify([id, stage, repo, plan, specs, statements, issues, doubles, noRequirement, details]);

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

// startTrace returns show, which draws a session, or puts it away for null.
export function startTrace() {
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
    $("trace").hidden = true;
  }

  async function load(id) {
    const mine = ++turn;
    let report = null;
    let problem = "";
    try {
      report = await readTrace(id);
    } catch (error) {
      if (mine !== turn) return;
      seen = ""; // the next change of the page asks again
      if (error.status !== 404) problem = error.message; // 404: the specification belongs to an older plan
    }
    if (mine !== turn) return;
    $("trace").hidden = !report && !problem;
    write("trace-problem", problem);
    write("trace-state", report ? `${coverageText(report)} ${gapsText(report.gaps)}` : "");
    $("trace-gaps").replaceChildren(...(report?.gaps ?? []).map(drawGap));
    $("trace-gaps").hidden = !report?.gaps.length;
  }

  function drawGap({ kind, numbers, text, critical }) {
    const item = make("li");
    item.append(make("strong", `${kindText(kind)}: ${numbers.join(", ")}`));
    if (critical) item.append(" ", make("span", "Critical", "critical"));
    item.append(make("p", text));
    return item;
  }

  return { show };
}
