// How the specification became better: the points of every revision in a table, and for one that is opened what is
// different from the one before. The server compares; the page only shows it.
import { topicName } from "./design.mjs";
import { nameOf } from "./quality.mjs";
import { compareRevisions, readRevisions } from "./sessions.mjs";

const points = (n) => `${n} ${n === 1 ? "point" : "points"}`;

export function changeText(change) {
  if (!change) return "no change";
  return `${points(Math.abs(change))} ${change > 0 ? "gained" : "lost"}`;
}

export const pointsText = ({ points: got, of, counted }) => (counted ? `${got} of ${of}` : "not counted");

// countText says how many revisions there are, and what can be done with them.
export function countText(count) {
  if (count === 1) return "There is only one revision, so there is nothing to compare.";
  return `${count} revisions, the newest first. Open one to see what is different from the one before.`;
}

const partNames = { from: "statements", critical: "critical or not", change: "what happens to the one in the repo" };

// partsText names the parts of a requirement that are different.
export const partsText = (parts) => parts.map((part) => (Object.hasOwn(partNames, part) ? partNames[part] : part)).join(", ");

// designFields names the fields of an entry of the design, in the order in which they are shown.
const designFields = { text: "Text", why: "Why", alternatives: "Not taken", evidence: "Places in the code" };
const fieldName = (kind, field) => (kind === "decision" && field === "text" ? "Decided" : designFields[field]);
const fieldText = (value) => (Array.isArray(value) ? value.join(", ") : value) || "nothing";

// designName says what an entry of the design is: a part about a topic, a decision or a topic that does not apply.
export function designName({ kind, topic, text }) {
  if (kind === "decision") return `Decision: ${text}`;
  return kind === "not_needed" ? `${topicName(topic)}, which does not apply` : topicName(topic);
}

// designLines returns the old and the new text of each field of the design that is different.
export const designLines = ({ kind, parts, before, after }) => Object.keys(designFields).filter((field) => parts.includes(field))
  .flatMap((field) => [`${fieldName(kind, field)} before: ${fieldText(before[field])}`, `${fieldName(kind, field)} now: ${fieldText(after[field])}`]);

const hasReports = (session) => Object.keys(session?.reports ?? {}).length > 0;

// signatureOf changes with every run of improving. What a revision says never changes without its time.
const signatureOf = ({ id, reports }) => JSON.stringify([id, Object.entries(reports).map(([hash, { time }]) => [hash, time])]);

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

// startRevisions returns show, which draws a session, or puts it away for null.
export function startRevisions() {
  let shown = ""; // id of the session
  let seen = ""; // signature of what was asked for last
  let turn = 0; // counts the questions about the table, so that a slow old answer does not win
  let opening = 0; // the same for the comparison
  let opened = null; // the button of the open revision

  function show(session) {
    if (!hasReports(session)) {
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
    close();
    $("revisions").hidden = true;
  }

  function close() {
    opening++;
    opened?.setAttribute("aria-expanded", "false");
    opened = null;
    $("revisions-view").replaceChildren();
    $("revisions-view").hidden = true;
  }

  async function load(id) {
    const mine = ++turn;
    let list = [];
    let problem = "";
    try {
      list = (await readRevisions(id)).revisions;
    } catch (error) {
      if (mine !== turn) return;
      seen = ""; // the next change of the page asks again
      problem = error.message;
    }
    if (mine !== turn) return;
    close();
    $("revisions").hidden = !list.length && !problem;
    write("revisions-problem", problem);
    write("revisions-state", list.length ? countText(list.length) : "");
    $("revisions-table").replaceChildren(...(list.length ? drawTable(id, list) : []));
    $("revisions-scroll").hidden = !list.length;
  }

  function drawTable(id, list) {
    const names = [...new Set(list.flatMap((one) => one.categories.map(({ name }) => name)))];
    const title = (text, scope) => {
      const cell = make("th", text);
      cell.setAttribute("scope", scope);
      return cell;
    };
    const head = make("tr");
    head.append(...["Revision", "Score", ...names.map(nameOf)].map((text) => title(text, "col")));
    const rows = list.map((one, i) => {
      const row = make("tr");
      const text = `${list.length - i}: ${new Date(one.time).toLocaleString()}`;
      const first = title("", "row");
      // The oldest one has nothing before it.
      if (i === list.length - 1) first.append(text);
      else first.append(makeButton(id, text, list[i + 1], one));
      row.append(first, make("td", `${one.score} of 100`), ...names.map((name) => {
        const category = one.categories.find((c) => c.name === name);
        return make("td", category ? pointsText(category) : "not counted");
      }));
      return row;
    });
    const top = make("thead");
    const body = make("tbody");
    top.append(head);
    body.append(...rows);
    return [top, body];
  }

  function makeButton(id, text, before, after) {
    const button = make("button", text);
    button.setAttribute("type", "button");
    button.setAttribute("aria-expanded", "false");
    button.setAttribute("aria-controls", "revisions-view");
    button.addEventListener("click", () => {
      const again = opened === button;
      close();
      write("revisions-problem", "");
      if (!again) open(id, button, text, before, after);
    });
    return button;
  }

  async function open(id, button, text, before, after) {
    const mine = ++opening;
    opened = button;
    button.setAttribute("aria-expanded", "true");
    try {
      const difference = await compareRevisions(id, before.hash, after.hash);
      if (mine !== opening) return;
      $("revisions-view").replaceChildren(...drawDifference(text, difference));
      $("revisions-view").hidden = false;
    } catch (error) {
      if (mine !== opening) return;
      close();
      write("revisions-problem", error.message);
    }
  }

  function drawDifference(text, { before, after, change, categories, findings, requirements, design }) {
    const state = make("p", `From ${before} to ${after} of 100 points: ${changeText(change)}.`);
    state.setAttribute("role", "status");
    return [
      make("h4", `Revision ${text}, compared with the one before`), state,
      ...drawList("Points of each category", categories, (one) =>
        make("li", `${nameOf(one.name)}: ${pointsText(one.before)}, then ${pointsText(one.after)}: ${changeText(one.change)}`)),
      ...drawList("Findings that are gone", findings.gone, drawFinding),
      ...drawList("New findings", findings.new, drawFinding),
      ...drawList("Findings that are still there", findings.still, drawFinding),
      ...drawList("Requirements added", requirements.added, drawRequirement),
      ...drawList("Requirements changed", requirements.changed, drawChanged),
      ...drawList("Requirements removed", requirements.removed, drawRequirement),
      ...drawDesign(design),
    ];
  }

  // drawDesign shows nothing if the answer does not speak of the design.
  function drawDesign(design) {
    if (!design) return [];
    const { added, changed, removed } = design;
    if (!added.length && !changed.length && !removed.length) return [make("h5", "Technical design"), make("p", "There is no change.")];
    return [
      ...drawList("Technical design: added", added, drawDesignEntry),
      ...drawList("Technical design: changed", changed, drawDesignChange),
      ...drawList("Technical design: removed", removed, drawDesignEntry),
    ];
  }

  function drawDesignEntry(entry) {
    const item = make("li");
    item.append(make("strong", designName(entry)));
    for (const field of Object.keys(designFields)) {
      const said = field === "text" && entry.kind === "decision"; // it is the name
      if (entry[field]?.length && !said) item.append(make("p", `${fieldName(entry.kind, field)}: ${fieldText(entry[field])}`, "said"));
    }
    return item;
  }

  function drawDesignChange(change) {
    const item = make("li");
    item.append(make("strong", designName(change.after)), ...designLines(change).map((line) => make("p", line, "said")));
    return item;
  }

  // drawList says "None." for an empty list, so that nobody has to guess whether something is missing.
  function drawList(title, entries, draw) {
    const list = make("ul");
    list.append(...entries.map(draw));
    return [make("h5", entries.length ? `${title} (${entries.length})` : title), entries.length ? list : make("p", "None.")];
  }

  function drawFinding({ category, severity, place, wrong }) {
    const item = make("li");
    item.append(make("strong", `${nameOf(severity)} in ${nameOf(category)}, ${place}:`), ` ${wrong}`);
    return item;
  }

  function drawRequirement({ id, name, text }) {
    const item = make("li");
    item.append(make("strong", `${id} ${name}:`), ` ${text}`);
    return item;
  }

  function drawChanged({ id, parts, before, after }) {
    const item = make("li");
    item.append(make("strong", `${id} ${after.name}`), `, different: ${partsText(parts)}`);
    for (const key of ["name", "text"]) {
      if (before[key] !== after[key]) item.append(make("p", `Before: ${before[key]}`), make("p", `Now: ${after[key]}`));
    }
    return item;
  }

  return { show };
}
