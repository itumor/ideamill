// Writing the specification. Below the plan one button runs a list of steps one after the other and says which one
// runs. A later part of the specification is one more entry in steps.
import { designProblems } from "./design.mjs";
import { isOnGitHub } from "./plan.mjs";
import { scoreText } from "./quality.mjs";
import {
  checkAssumptions, readCode, readReadiness, readSession, readSpec, reviewSpec, writeDesign, writeSpec,
} from "./sessions.mjs";

// A step has a name and run(session, hash), which gets the session as it is stored now and the hash of its plan. run
// returns {done, problem}, both optional: what the person should know. After a problem the next step still runs; an
// error that run throws ends the list.
export const steps = [
  { name: "read the code", run: readTheCode },
  { name: "assumptions", run: checkTheAssumptions },
  { name: "requirements", run: writeRequirements },
  { name: "technical design", run: writeTheDesign },
  { name: "another look at the whole", run: reviewTheSpec },
];

// The specification can be written without the code, so nothing here ends the list.
async function readTheCode({ id, repo, repos, code }) {
  if (!repo || !isOnGitHub(repo) || !repos?.[repo]?.names?.length || code?.[repo]?.commit) return {};
  try {
    await readCode(id, repo);
    return {};
  } catch (error) {
    return { problem: `${error.message} The specification goes on without the code.` };
  }
}

// Like the code, the states of the assumptions are a help, so an error does not end the list.
async function checkTheAssumptions({ id, statements }, hash) {
  if (!Object.values(statements ?? {}).some(({ kind, gone }) => kind === "assumption" && !gone)) return {};
  try {
    const { checks } = await checkAssumptions(id, hash);
    const states = Object.values(checks).map(({ state }) => state);
    if (!states.length) return {};
    const counts = ["confirmed", "refuted", "unknown"].map((name) => `${states.filter((state) => state === name).length} ${name}`);
    return { done: `Technical assumptions: ${counts.join(", ")}.` };
  } catch (error) {
    return { problem: `${error.message} The specification goes on without checking the assumptions.` };
  }
}

async function writeRequirements({ id }, hash) {
  const { spec, failed } = await writeSpec(id, hash);
  const plain = spec.requirements.flatMap(({ scenarios }) => scenarios).filter((scenario) => scenario.plain).length;
  const words = plain ? ` Scenarios that Ideamill made without the model: ${plain}. Press the button again to have them worded.` : "";
  return { done: `Requirements in the specification: ${spec.requirements.length}.${words}`, problem: failed };
}

// A design that fits the plan stays, so that no edit of a person gets lost.
async function writeTheDesign({ id, specs, design_code: designCode }, hash) {
  if (!specs?.[hash]) return {};
  if (specs[hash].design && designCode?.[hash]?.plan_sha256 === hash && !designProblems(await readSpec(id)).length) return {};
  const { spec, failed } = await writeDesign(id, hash);
  if (failed) return { problem: failed };
  const { depth, parts, decisions } = spec.design;
  return { done: `Technical design (${depth}): ${parts.length} parts, ${decisions.length} decisions.` };
}

// The specification is there already, so a review that fails is only a problem. A session without the field reviews
// comes from a server that has no such call.
async function reviewTheSpec({ id, specs, reviews }, hash) {
  if (!reviews || !specs?.[hash]) return {};
  try {
    return { done: `The specification was looked at once more: ${scoreText(await reviewSpec(id, hash))} The reasons stand below under "Quality".` };
  } catch (error) {
    return { problem: error.message };
  }
}

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

const signatureOf = ({ plan }) => JSON.stringify(plan);

// startWriteSpec connects the button with a list of steps. changed gets the session after the last step. The result's
// show draws a session, or puts it away for null.
export function startWriteSpec(changed, list = steps) {
  const states = new Map(); // id of a session -> what the page knows about its steps
  let shown = null;

  function stateOf(id) {
    if (!states.has(id)) states.set(id, { signature: "", working: "", problems: [], done: [] });
    return states.get(id);
  }

  function show(session) {
    shown = session;
    if (session) draw();
  }

  const drawIfShown = (id) => { if (shown?.id === id) draw(); };

  async function send() {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working) return;
    const signature = signatureOf(shown);
    Object.assign(state, { signature, working: "Ideamill is looking at the saved plan.", problems: [], done: [] });
    draw();
    try {
      const { plan, plan_sha256: hash } = await readReadiness(id);
      if (signatureOf({ plan }) !== signature) throw new Error("Look at the plan again, then press the button: it was changed meanwhile.");
      for (const [i, step] of list.entries()) {
        state.working = `Step ${i + 1} of ${list.length} runs: ${step.name}. This can take many minutes.`;
        drawIfShown(id);
        const { done, problem } = (await step.run(await readSession(id), hash)) ?? {};
        if (done) state.done.push(done);
        if (problem) state.problems.push(problem);
      }
    } catch (error) {
      state.problems.push(error.message);
    }
    try {
      const newer = await readSession(id); // it has what the steps stored, also those before an error
      state.signature = signatureOf(newer);
      state.working = "";
      if (shown?.id === id) changed(newer); // calls show
    } catch (error) {
      state.working = "";
      state.problems.push(error.message);
    }
    drawIfShown(id);
  }

  function draw() {
    $("writespec").hidden = !shown.plan;
    if (!shown.plan) return;
    const state = stateOf(shown.id);
    const current = state.signature === signatureOf(shown); // what was said about another plan is over
    // The button stays enabled for the focus; it does nothing while a step runs.
    if (state.working) $("writespec-send").setAttribute("aria-disabled", "true");
    else $("writespec-send").removeAttribute("aria-disabled");
    write("writespec-working", state.working || (current ? state.done.join(" ") : ""));
    write("writespec-problem", current ? state.problems.join(" ") : "");
  }

  $("writespec-send").addEventListener("click", send);

  return { show };
}
