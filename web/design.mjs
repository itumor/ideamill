// The technical design of a plan. Below the requirements the page shows its parts and decisions with the places in the
// code that they rest on. A person can edit every text; saving them takes the approval back.
import { readSession, readSpec, saveSpec } from "./sessions.mjs";

// The key of a problem of the design. The other problems of a specification are about its requirements.
const designKey = "Design";

export const designProblems = ({ problems }) => problems.filter(({ key }) => key === designKey).map(({ text }) => text);

export const topicName = (topic) => {
  const words = topic.replaceAll("_", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
};

// placesOf says where in the code the evidence with these ids stands. code is the one that the design was written with.
export const placesOf = (ids, code) => ids.map((id) => {
  const found = code?.evidence?.find((one) => one.id === id);
  return found ? `${id}: ${found.file}, line ${found.line}, commit ${code.commit.slice(0, 7)}: ${found.says}` : `${id}: this evidence does not exist`;
});

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

function make(tag, text, className) {
  const element = document.createElement(tag);
  element.textContent = text;
  if (className) element.className = className;
  return element;
}

const hasDesign = ({ specs }) => Object.values(specs ?? {}).some((spec) => spec.design);
const textOf = (design) => JSON.stringify(design);
const linesOf = (text) => text.split("\n").filter((line) => line.trim() !== "");

// startDesign connects the controls. changed gets the session after the design was saved. The result's show draws a
// session, or puts it away for null.
export function startDesign(changed) {
  const states = new Map(); // id of a session -> what the page knows of its design
  let shown = null;
  let drawn = null; // {state, report, draft} that stands in the list, so that typing keeps the focus

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        report: null, // the newest answer about the specification
        draft: null, // the design in the page, with the edits
        base: "", // text of the saved design that the draft started from
        seen: "", // what the session said when the report was asked for
        turn: 0, // counts the questions, so that a slow old answer does not win
        working: "", problem: "", done: "",
      });
    }
    return states.get(id);
  }

  const isDirty = (state) => state.draft !== null && textOf(state.draft) !== state.base;
  const signature = ({ plan, specs, design_code: code }) => JSON.stringify([plan, specs, code]);

  function show(session) {
    shown = session;
    if (!session) return;
    const state = stateOf(session.id);
    if (session.plan && hasDesign(session)) {
      if (state.seen !== signature(session)) load(session);
    } else if (!isDirty(state)) {
      Object.assign(state, { report: null, draft: null, base: "", seen: "", turn: state.turn + 1 });
    }
    draw();
  }

  async function load(session) {
    const state = stateOf(session.id);
    const turn = ++state.turn;
    state.seen = signature(session);
    try {
      const report = await readSpec(session.id);
      if (turn !== state.turn) return;
      state.problem = "";
      take(state, report);
    } catch (error) {
      if (turn !== state.turn) return;
      state.seen = ""; // ask again at the next chance
      state.problem = error.message;
    }
    if (shown?.id === session.id) draw();
  }

  // take puts a report into the state. Edits that nobody saved stay. If the saved design is another one than they
  // started from, the old hash stays too, so that saving cannot replace what the person did not see.
  function take(state, report) {
    const design = report.spec.design ?? null;
    if (isDirty(state) && textOf(design) !== state.base) {
      state.problem = "The saved design was changed meanwhile. Copy what you need, then drop your changes to see it.";
      return;
    }
    state.report = report;
    if (isDirty(state)) return;
    state.base = design ? textOf(design) : "";
    state.draft = design && JSON.parse(state.base);
  }

  async function save() {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working || !state.draft) return;
    if (!isDirty(state)) {
      Object.assign(state, { problem: "", done: "There is nothing to save." });
      draw();
      return;
    }
    Object.assign(state, { working: "Ideamill is saving the design.", problem: "", done: "" });
    draw();
    const sent = textOf(state.draft);
    let newer = null;
    try {
      const { plan_sha256: hash, spec_sha256: specHash, spec } = state.report;
      const report = await saveSpec(id, hash, specHash, { ...spec, design: JSON.parse(sent) });
      state.turn++; // an answer from before the saving is old
      state.report = report;
      state.base = textOf(report.spec.design);
      if (textOf(state.draft) === sent) state.draft = JSON.parse(state.base); // or the person went on typing
      state.done = "The design is saved.";
      newer = await readSession(id); // the approval can be gone
    } catch (error) {
      state.problem = error.message;
    }
    state.working = "";
    if (shown?.id !== id) return;
    if (newer) changed(newer); // calls show
    else draw();
  }

  function drop() {
    const state = stateOf(shown.id);
    if (state.working) return;
    Object.assign(state, { report: null, draft: null, base: "", seen: "", problem: "", done: "Your changes are dropped." });
    show(shown);
    $("design-title").focus(); // the button is gone
  }

  function draw() {
    const { plan, specs, design_code: code } = shown;
    const state = stateOf(shown.id);
    const { report, draft } = state;
    const visible = Boolean(plan) && Object.keys(specs ?? {}).length > 0;
    $("design").hidden = !visible && !isDirty(state);
    if ($("design").hidden) return;

    write("design-state", stateText(state));
    const problems = report && draft ? designProblems(report) : [];
    $("design-problems").replaceChildren(...problems.map((text) => make("li", text)));
    if (drawn?.state !== state || drawn.report !== report || drawn.draft !== draft) {
      $("design-view").replaceChildren(...(draft ? drawDesign(state, code?.[report.plan_sha256]) : []));
      drawn = { state, report, draft };
    }
    $("design-buttons").hidden = !draft;
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working) $("design-save").setAttribute("aria-disabled", "true");
    else $("design-save").removeAttribute("aria-disabled");
    drawEdits(state);
  }

  // drawEdits writes what changes while a person types.
  function drawEdits(state) {
    $("design-drop").hidden = !isDirty(state);
    write("design-working", state.working || state.done);
    write("design-problem", state.problem);
  }

  function stateText({ report, draft }) {
    if (!draft) return hasDesign(shown) ? "Ideamill is reading the design." : "This plan has no technical design. Press \"Write the specification\" to get one.";
    const words = `The depth is ${draft.depth}: it follows from the number of tickets, their risk and the requirements. A changed design needs a new approval.`;
    const writtenFor = shown.design_code?.[report.plan_sha256]?.plan_sha256;
    if (writtenFor === report.plan_sha256) return words;
    return `The plan changed after this design was written. Press "Write the specification" to bring it up to date. ${words}`;
  }

  function drawDesign(state, code) {
    let last = 0;
    // field returns a label with a text that a person can edit.
    function field(label, value, set) {
      const area = document.createElement("textarea");
      area.id = `design-text-${++last}`;
      area.value = value;
      area.rows = Math.min(12, 1 + Math.max(1, value.split("\n").length, Math.ceil(value.length / 80)));
      area.addEventListener("input", () => {
        set(area.value);
        state.done = "";
        drawEdits(state);
      });
      const name = make("label", label);
      name.htmlFor = area.id;
      return [name, area];
    }
    function places(ids) {
      if (!ids.length) return [];
      const list = make("ul", "");
      list.append(...placesOf(ids, code).map((text) => make("li", text)));
      return [make("p", "What the code says:"), list];
    }

    const { parts, decisions, not_needed: notNeeded } = state.draft;
    const nodes = parts.map((part) => {
      const box = make("div", "", "part");
      box.append(...field(topicName(part.topic), part.text, (text) => { part.text = text; }), ...places(part.evidence));
      return box;
    });
    if (decisions.length) nodes.push(make("h4", "Technical decisions"));
    decisions.forEach((one, i) => {
      const box = make("div", "", "decision");
      box.append(
        make("h5", `Decision ${i + 1}`),
        ...field(`What was decided (decision ${i + 1})`, one.what, (text) => { one.what = text; }),
        ...field(`Why (decision ${i + 1})`, one.why, (text) => { one.why = text; }),
        ...field(`What was not taken, one alternative in each line (decision ${i + 1})`, one.alternatives.join("\n"), (text) => { one.alternatives = linesOf(text); }),
        ...places(one.evidence),
      );
      nodes.push(box);
    });
    if (notNeeded.length) nodes.push(make("h4", "Topics that do not apply"));
    for (const skip of notNeeded) {
      const box = make("div", "", "part");
      box.append(...field(`${topicName(skip.topic)}: why it does not apply`, skip.why, (text) => { skip.why = text; }));
      nodes.push(box);
    }
    return nodes;
  }

  $("design-save").addEventListener("click", save);
  $("design-drop").addEventListener("click", drop);

  return { show };
}
