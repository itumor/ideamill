// The requirements of a plan. Below the plan the page shows for each epic what a factory and OpenSpec get: each
// requirement with its scenarios, its source and its problems. A person can correct names, texts and steps, and take a
// requirement out with a reason; saving that takes the approval back. All of it is folded until somebody needs it.
import { plainWords } from "./interview.mjs";
import { readSession, readSpec, saveSpec } from "./sessions.mjs";

const copy = (value) => JSON.parse(JSON.stringify(value));
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const oneLine = (text) => text.replace(/\s+/g, " ").trim();

// The lists of steps of a scenario, in their order.
const stepKinds = ["given", "when", "then"];

// byEpic returns [{title, requirements}] in the order of the epics, then what names an epic that the plan does not have.
export function byEpic(plan, requirements) {
  const epics = plan.epics ?? [];
  const groups = epics.map(({ key, title }) => ({ title: title || key, requirements: requirements.filter((r) => r.epic === key) }));
  const others = requirements.filter((r) => !epics.some(({ key }) => key === r.epic));
  if (others.length) groups.push({ title: "Without an epic of the plan", requirements: others });
  return groups;
}

// newest follows the number of a statement to the one that took its place, by the rule of Session.FollowSpec.
function newest(id, followed) {
  const seen = new Set();
  let now = id;
  while (!seen.has(now) && Object.hasOwn(followed ?? {}, now)) {
    seen.add(now);
    now = followed[now];
  }
  return now;
}

// statementsOf says what the statements are from which the requirement comes. statements and followed are those of the session.
export const statementsOf = ({ from }, statements, followed) => [...new Set((from ?? []).map((number) => newest(`S${number}`, followed)))].map((id) => {
  const found = statements?.[id];
  if (!found) return `${id}: this statement does not exist`;
  return `${id}: ${plainWords(found.text)}${found.gone ? " (no longer in the brief)" : ""}`;
});

// criterionText names the ticket of a criterion with its title.
export const criterionText = ({ ticket, text }, plan) =>
  `${(plan.tickets ?? []).find(({ key }) => key === ticket)?.title || ticket}: ${text}`;

// problemsBeside returns the problems that concern the requirement or the scenario with this number.
export const problemsBeside = (id, problems) => problems.filter(({ key }) => key === id).map(({ text }) => text);

// otherProblems returns the ones that concern no requirement. Those of the design stand beside the design.
export function otherProblems(requirements, problems) {
  const known = new Set(["Design", ...requirements.flatMap((r) => [r.id, ...(r.scenarios ?? []).map(({ id }) => id)])]);
  return problems.filter(({ key }) => !known.has(key)).map(({ key, text }) => `${key}: ${text}`);
}

// losesPlace returns the criteria that no other requirement carries once this one is out. out has the ones that are out
// already, by their number.
export function losesPlace(id, requirements, out) {
  const criteria = (list) => list.flatMap((r) => r.scenarios ?? []).flatMap(({ of }) => of ?? []);
  const stay = criteria(requirements.filter((r) => r.id !== id && !Object.hasOwn(out, r.id)));
  const lost = [];
  for (const one of criteria(requirements.filter((r) => r.id === id))) {
    if (![...stay, ...lost].some(({ ticket, text }) => ticket === one.ticket && text === one.text)) lost.push(one);
  }
  return lost;
}

// corrected returns the requirements to save: without those that are out, and with the mark edited on each that differs
// from the stored one. Only these lose their blank steps. A requirement of the repo that gets another name is renamed.
export function corrected(stored, draft, out) {
  return draft.filter(({ id }) => !Object.hasOwn(out, id)).map((now) => {
    const old = stored.find(({ id }) => id === now.id);
    if (same(old, now)) return old;
    const next = copy(now);
    for (const scenario of next.scenarios ?? []) {
      for (const kind of stepKinds) if (scenario[kind]) scenario[kind] = scenario[kind].filter((step) => step.trim() !== "");
    }
    if (same(old, next)) return old;
    if (old && next.change === "modified" && next.name !== old.name) Object.assign(next, { change: "renamed", was: old.name });
    else if (next.change === "renamed" && next.name === next.was) {
      next.change = "modified";
      delete next.was;
    }
    return { ...next, edited: true };
  });
}

// goOn returns the draft after a save: what the server stored, but with what the person changed since it was sent.
export const goOn = (saved, sent, draft) => saved.map((r) => {
  const now = draft.find(({ id }) => id === r.id);
  return copy(now && !same(now, sent.find(({ id }) => id === r.id)) ? now : r);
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

function listOf(texts, className) {
  if (!texts.length) return [];
  const list = make("ul", "", className);
  list.append(...texts.map((text) => make("li", text)));
  return [list];
}

const hasSpec = ({ plan, specs }) => Boolean(plan) && Object.keys(specs ?? {}).length > 0;

// startRequirements connects the controls. changed gets the session after the requirements were saved. The result's show
// draws a session, or puts it away for null.
export function startRequirements(changed) {
  const states = new Map(); // id of a session -> what the page knows of its requirements
  let shown = null;
  let drawn = null; // {state, report, draft} that stands in the list, so that typing keeps the focus
  let told = ""; // the problems that opened the fields, so that the person can fold them again

  function stateOf(id) {
    if (!states.has(id)) states.set(id, { turn: 0, working: "", ...nothing(), problem: "", done: "" });
    return states.get(id);
  }

  // nothing is a state without an answer and without edits.
  const nothing = () => ({
    report: null, // the newest answer about the specification
    stored: [], // the saved requirements that the draft started from
    draft: null, // the requirements in the page, with the edits
    out: {}, // number of a requirement that the person takes out -> the reason
    asking: null, // {id, reason, problem} while the person is asked for a reason
    seen: "", // what the session said when the report was asked for
  });

  const isDirty = ({ stored, draft, out }) => draft !== null && (Object.keys(out).length > 0 || !same(stored, draft));
  // isOpenWork tells whether folding would hide something that the person began and did not save.
  const isOpenWork = (state) => isDirty(state) || state.asking !== null;
  const signature = ({ plan, specs, statements, followed, design_code: code }) => JSON.stringify([plan, specs, statements, followed, code]);

  function show(session) {
    if (session?.id !== shown?.id) { // the person left the idea
      $("requirements-fold").open = false;
      told = "";
    }
    shown = session;
    if (!session) return;
    const state = stateOf(session.id);
    if (hasSpec(session)) {
      if (state.seen !== signature(session)) load(session);
    } else if (!isDirty(state)) {
      Object.assign(state, nothing(), { turn: state.turn + 1 }); // turn counts the questions, so that a slow old answer does not win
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

  // take puts a report into the state. Edits that nobody saved stay. If the saved requirements are other ones than they
  // started from, the old hash stays too, so that saving cannot replace what the person did not see.
  function take(state, report) {
    const stored = report.spec?.requirements ?? [];
    if (isDirty(state)) {
      if (same(stored, state.stored)) state.report = report;
      else state.problem = "The saved requirements were changed meanwhile. Copy what you need, then drop your changes to see them.";
      return;
    }
    Object.assign(state, { report, stored });
    if (!same(stored, state.draft)) Object.assign(state, { draft: copy(stored), asking: null });
  }

  async function save() {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working || !state.draft) return;
    const sent = corrected(state.stored, state.draft, state.out);
    const nameless = sent.find((r) => r.edited && !r.name);
    if (state.asking) {
      ask(state, { ...state.asking, problem: "Take the requirement out or keep it, then save." });
      return;
    }
    if (nameless) {
      Object.assign(state, { problem: `Give the requirement ${nameless.id} a name.`, done: "" });
      draw();
      $(idOf(nameless.id, "name"))?.focus();
      return;
    }
    if (same(sent, state.stored)) {
      Object.assign(state, { draft: copy(state.stored), problem: "", done: "There is nothing to save." });
      draw();
      return;
    }
    Object.assign(state, { working: "Ideamill is saving the requirements.", problem: "", done: "" });
    draw();
    const before = copy(state.draft);
    const out = { ...state.out };
    let newer = null;
    try {
      const { plan_sha256: hash, spec_sha256: specHash, spec } = state.report;
      const report = await saveSpec(id, hash, specHash, { ...spec, requirements: sent }, out);
      state.turn++; // an answer from before the saving is old
      const saved = report.spec.requirements;
      const stays = (number) => saved.some((r) => r.id === number);
      state.draft = goOn(saved, before, state.draft); // the person can have gone on typing
      state.out = Object.fromEntries(Object.entries(state.out).filter(([number]) => stays(number)));
      if (state.asking && !stays(state.asking.id)) state.asking = null;
      Object.assign(state, { report, stored: saved, done: "The requirements are saved." });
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
    Object.assign(state, nothing(), { problem: "", done: "Your changes are dropped." });
    show(shown);
    $("requirements-title").focus(); // the button is gone
  }

  const idOf = (...parts) => ["requirement", ...parts].join("-");

  // redraw draws the list again after a button in it was used, which can be gone, and moves the focus.
  function redraw(state, focus) {
    state.done = "";
    drawn = null;
    draw();
    $(focus)?.focus();
  }

  function ask(state, asking) {
    state.asking = asking;
    redraw(state, idOf(asking.id, "reason"));
  }

  function draw() {
    const { plan, statements } = shown;
    const state = stateOf(shown.id);
    const { report, draft } = state;
    $("requirements").hidden = !hasSpec(shown) && !isDirty(state);
    if ($("requirements").hidden) return;

    write("requirements-state", draft
      ? "A factory and OpenSpec get these requirements. One that you correct keeps your words when the specification is written again. A change needs a new approval."
      : "Ideamill is reading the requirements.");
    $("requirements-problems").replaceChildren(...(draft ? otherProblems(draft, report.problems ?? []) : []).map((text) => make("li", text)));
    if (drawn?.state !== state || drawn.report !== report || drawn.draft !== draft) {
      const focus = focusIn();
      $("requirements-view").replaceChildren(...(draft ? drawEpics(state, plan ?? {}, statements) : []));
      drawn = { state, report, draft };
      focus();
    }
    $("requirements-buttons").hidden = !draft;
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working) $("requirements-save").setAttribute("aria-disabled", "true");
    else $("requirements-save").removeAttribute("aria-disabled");
    write("requirements-count", draft ? `${draft.length} ${draft.length === 1 ? "requirement" : "requirements"}` : "");
    drawEdits(state);
  }

  // unfold opens the fields for unsaved work and for a new problem. It never folds them.
  function unfold(state) {
    const wrong = (state.report?.problems ?? []).filter(({ key }) => key !== "Design"); // that stands beside the design
    const problems = state.problem || wrong.length ? JSON.stringify([state.problem, wrong]) : "";
    if (isOpenWork(state) || (problems && problems !== told)) $("requirements-fold").open = true;
    told = problems;
  }

  // focusIn returns a function that gives the focus back to the control that has it now, if it is in the list.
  function focusIn() {
    const { id, selectionStart: start, selectionEnd: end } = document.activeElement ?? {};
    return () => {
      const control = id?.startsWith("requirement-") && $(id);
      if (!control) return;
      control.focus();
      if (typeof start === "number") control.setSelectionRange?.(start, end);
    };
  }

  // drawEdits writes what changes while a person types.
  function drawEdits(state) {
    $("requirements-drop").hidden = !isDirty(state);
    write("requirements-working", state.working || state.done);
    write("requirements-problem", state.problem);
    unfold(state);
  }

  function drawEpics(state, plan, statements) {
    return byEpic(plan, state.draft).flatMap(({ title, requirements }) => [
      make("h4", title),
      ...(requirements.length ? requirements.map((r) => drawRequirement(state, plan, statements, r)) : [make("p", "This epic has no requirements.")]),
    ]);
  }

  // field returns a label with a text that a person can edit.
  function field(state, id, label, value, set) {
    const area = document.createElement("textarea");
    area.id = id;
    area.value = value;
    area.rows = Math.min(12, Math.max(1, value.split("\n").length, Math.ceil(value.length / 80)));
    area.addEventListener("input", () => {
      set(area.value);
      state.done = "";
      drawEdits(state);
    });
    const name = make("label", label);
    name.htmlFor = id;
    return [name, area];
  }

  function button(id, text, press) {
    const element = make("button", text);
    element.type = "button";
    element.id = id;
    element.addEventListener("click", press);
    return element;
  }

  function drawRequirement(state, plan, statements, r) {
    const box = make("div", "", "requirement");
    const title = make("h5", `Requirement ${r.id}`);
    title.id = idOf(r.id, "title");
    title.setAttribute("tabindex", "-1"); // a link under "Quality" can lead here
    box.setAttribute("role", "group");
    box.setAttribute("aria-labelledby", title.id);
    box.append(title);
    if (Object.hasOwn(state.out, r.id)) {
      box.append(
        make("p", r.name),
        make("p", `It is taken out when you save. The reason: ${state.out[r.id]}`),
        button(idOf(r.id, "back"), `Put ${r.id} back`, () => {
          delete state.out[r.id];
          redraw(state, idOf(r.id, "out"));
        }),
      );
      return box;
    }

    const problems = state.report.problems ?? [];
    const sources = statementsOf(r, statements, shown.followed);
    box.append(
      ...listOf(problemsBeside(r.id, problems), "wrong"),
      make("p", `Kind: ${r.kind}. ${r.critical ? "Critical." : "Not critical."}${r.edited ? " Corrected by a person." : ""}`),
    );
    if (r.change && r.change !== "added") {
      box.append(make("p", `It changes the capability ${r.spec} of the repo: ${r.change}.${r.was ? ` The old name: ${r.was}.` : ""}${r.reason ? ` The reason: ${r.reason}` : ""}`));
    }
    // The name of a removed one says what is removed.
    if (r.change === "removed") box.append(make("p", `Name: ${r.name}`));
    else box.append(...field(state, idOf(r.id, "name"), `Name of ${r.id}`, r.name, (text) => { r.name = oneLine(text); }));
    box.append(
      ...field(state, idOf(r.id, "text"), `Text of ${r.id}`, r.text, (text) => { r.text = text; }),
      make("p", sources.length ? "It comes from these statements:" : "It names no statement from which it comes."),
      ...listOf(sources),
      ...(r.scenarios ?? []).map((scenario) => drawScenario(state, plan, problems, scenario)),
      ...drawTakeOut(state, plan, r),
    );
    return box;
  }

  function drawScenario(state, plan, problems, scenario) {
    const { id } = scenario;
    const box = make("div", "", "scenario");
    const title = make("h6", `Scenario ${id}: ${scenario.name}`);
    title.id = idOf(id, "title");
    title.setAttribute("tabindex", "-1");
    box.append(title, ...listOf(problemsBeside(id, problems), "wrong"));
    for (const kind of stepKinds) {
      const word = kind.toUpperCase();
      const steps = scenario[kind] ?? [];
      steps.forEach((step, i) => {
        box.append(
          ...field(state, idOf(id, kind, i), `${word}, step ${i + 1} of ${id}`, step, (text) => { steps[i] = oneLine(text); }),
          button(idOf(id, kind, i, "out"), `Take out ${word}, step ${i + 1} of ${id}`, () => {
            steps.splice(i, 1);
            // The way on is the step that moved up, or the button that adds one.
            redraw(state, i < steps.length ? idOf(id, kind, i) : idOf(id, kind, "add"));
          }),
        );
      });
      box.append(button(idOf(id, kind, "add"), `Add a step to ${word} of ${id}`, () => {
        scenario[kind] = [...steps, ""];
        redraw(state, idOf(id, kind, steps.length));
      }));
    }
    const criteria = (scenario.of ?? []).map((one) => criterionText(one, plan));
    box.append(make("p", criteria.length ? "It comes from these criteria:" : "It names no criterion from which it comes."), ...listOf(criteria));
    return box;
  }

  function drawTakeOut(state, plan, r) {
    const { asking } = state;
    if (asking?.id !== r.id) {
      return [button(idOf(r.id, "out"), `Take out ${r.id}`, () => ask(state, { id: r.id, reason: "", problem: "" }))];
    }
    const lost = losesPlace(r.id, state.draft, state.out).map((one) => criterionText(one, plan));
    const box = make("div", "", "leaving");
    const about = make("p", lost.length
      ? "These criteria lose their place. Each gets a plain scenario of its own when you save:"
      : "No criterion loses its place: other requirements carry them, or there are none.");
    const list = listOf(lost);
    const problem = make("p", asking.problem, "wrong");
    about.id = idOf(r.id, "lost");
    problem.id = idOf(r.id, "missing");
    problem.setAttribute("role", "alert");
    if (list.length) list[0].id = idOf(r.id, "criteria");
    const [name, area] = field(state, idOf(r.id, "reason"), `Why ${r.id} is taken out`, asking.reason, (text) => { asking.reason = text; });
    area.setAttribute("aria-describedby", [about, ...list, problem].map(({ id }) => id).join(" "));
    const buttons = make("div", "", "buttons");
    buttons.append(
      button(idOf(r.id, "sure"), `Take ${r.id} out with this reason`, () => {
        const reason = asking.reason.trim();
        if (!reason) {
          ask(state, { ...asking, problem: `Give a reason: ${r.id} is not taken out without one.` });
          return;
        }
        state.out[r.id] = reason;
        state.asking = null;
        redraw(state, idOf(r.id, "back"));
      }),
      button(idOf(r.id, "keep"), `Keep ${r.id}`, () => {
        state.asking = null;
        redraw(state, idOf(r.id, "out"));
      }),
    );
    box.append(about, ...list, name, area, problem, buttons);
    return [box];
  }

  // The space bar unfolds here; voice.mjs would start a recording with it.
  $("requirements-line").addEventListener("keydown", (event) => {
    if (event.key === " ") event.stopPropagation();
  });
  $("requirements-line").addEventListener("click", (event) => {
    const state = shown && stateOf(shown.id);
    if (!state || !$("requirements-fold").open || !isOpenWork(state)) return;
    event.preventDefault();
    state.done = "Save or drop your changes first. Then you can fold the requirements.";
    drawEdits(state);
  });
  $("requirements-save").addEventListener("click", save);
  $("requirements-drop").addEventListener("click", drop);

  return { show };
}
