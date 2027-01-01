// Writing the specification. Below the plan one button runs a list of steps one after the other and says which one
// runs. A later part of the specification is one more entry in steps. Improving is the last step and has a button of its own.
import { designProblems } from "./design.mjs";
import { unconfirmed } from "./interview.mjs";
import { isOnGitHub } from "./plan.mjs";
import { makeLink, scoreText } from "./quality.mjs";
import {
  checkAssumptions, improveSpec, readCode, readImproving, readReadiness, readSession, readSpec, reviewSpec, stopImproving, stopStep, writeDesign,
  writeSpec,
} from "./sessions.mjs";
import { beforeWriting, openQuestions } from "./settle.mjs";
import { noStep } from "./step.mjs";

// A step has a name and run(session, hash, tell), which gets the session as it is stored now, the hash of its plan, and a
// function that shows how far it is. run returns {done, problem}, both optional: what the person should know. After a
// problem the next step still runs; an error that run throws ends the list. A step that can be stopped has stop(id).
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

// improvement corrects the specification until it is good enough. It stands behind steps and not in it, so that the list of
// what makes a specification stays apart from what corrects one.
export const improvement = { name: "improve the specification", run: improveTheSpec, stop: stopImproving };

// What the button of improving runs alone. A click on it always says something, also if the present plan has no specification.
const improvementAlone = {
  ...improvement,
  run: async (session, hash, tell) => (session.specs?.[hash]
    ? improvement.run(session, hash, tell)
    : { problem: "Write the specification first: the present plan has none that could be improved." }),
};

const pause = (ms) => new Promise((resolve) => { setTimeout(resolve, ms); });

// The specification is there already, so an error is only a problem. A session without the field revisions comes from a
// server that has no such call.
async function improveTheSpec({ id, specs, revisions }, hash, tell = () => {}) {
  if (!revisions || !specs?.[hash]) return {};
  let running = true;
  const watch = async () => {
    while (running) {
      try {
        const now = await readImproving(id);
        if (running && now.running) tell(progressText(now));
      } catch {
        // The next look may work, and the answer of the run says what is wrong.
      }
      if (running) await pause(2000);
    }
  };
  watch();
  try {
    const result = await improveSpec(id, hash);
    const asked = result.asked ? ` New questions or open points for you: ${result.asked}. They stand under "Still to decide".` : "";
    const approve = result.changed ? " The specification is another one now and needs a new approval." : "";
    return { done: `${stopText(result)} ${scoreText(result)}${asked}${approve}` };
  } catch (error) {
    return { problem: error.message };
  } finally {
    running = false;
  }
}

const count = (n, one) => `${n} ${one}${n === 1 ? "" : "s"}`;

export const progressText = ({ round, limit, calls }) =>
  `${round ? `Round ${round} of at most ${limit}` : "The first look, before round 1"}, ${count(calls, "call")} of the model so far.`;

// stopText says why improving ended. refused is the sentence of the server about what it could not use of an improvement,
// if there is one. It stands in place of "nothing better", because nobody knows whether that would have been better.
export function stopText({ stop, rounds, refused }) {
  if (!refused || stop === "off") return reasonText(stop, rounds);
  if (stop === "no_gain") return `Improving ended after ${count(rounds, "round")}. ${refused} The best specification was kept.`;
  return `${reasonText(stop, rounds)} ${refused}`;
}

function reasonText(stop, rounds) {
  const after = `after ${count(rounds, "round")}`;
  switch (stop) {
    case "passed": return `Improving ended ${after}: the specification is good enough.`;
    case "limit": return `Improving ended ${after}: that is the limit. The best specification was kept.`;
    case "no_gain": return `Improving ended ${after}: the last one brought nothing better. The best specification was kept.`;
    case "questions": return `Improving ended ${after}: only you can go on. Answer what is open, or correct what is left yourself.`;
    case "stopped": return `Improving ended ${after}: you stopped it. The best specification so far was kept.`;
    case "failed": return `Improving ended ${after}: the model gave no answer. The best specification so far was kept.`;
    case "off": return "Improving is turned off with --spec-rounds.";
    default: return `Improving ended ${after}.`;
  }
}

// endedText says why the last run ended that made the present specification, also after the page was loaded again.
function endedText({ specs, revisions, refused }) {
  const [key, one] = Object.entries(revisions ?? {}).find(([, { plan_sha256: hash, spec }]) => specs?.[hash] && JSON.stringify(specs[hash]) === JSON.stringify(spec)) ?? [];
  return one ? stopText({ ...one, refused: refused?.[key] }) : "";
}

// assumptionsText says how many assumptions nobody confirmed and why that matters, or "" if there is none.
export const assumptionsText = (n) => (n === 0 ? ""
  : `${n === 1 ? "1 assumption is" : `${n} assumptions are`} not confirmed. Confirm or correct ${n === 1 ? "it" : "them"} first: if something critical rests on one, no ticket can start.`);

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

const signatureOf = ({ plan }) => JSON.stringify(plan);

// startWriteSpec connects the buttons with a list of steps and with the improvement. changed gets the session after the last step. The result's
// show draws a session, or puts it away for null. step is the line of step.mjs, which also knows an improvement that
// another page started. improved gets the session after the improvement ran here, which can have brought new questions.
export function startWriteSpec(changed, list = [...steps, improvement], step = noStep, improved = () => {}) {
  const states = new Map(); // id of a session -> what the page knows about its steps
  let shown = null;
  let assumptionsDrawn = ""; // the session and the text that stand in the line about the assumptions

  function stateOf(id) {
    if (!states.has(id)) states.set(id, { signature: "", working: "", problems: [], done: [], stop: null, halted: false, present: { signature: "", hash: "" } });
    return states.get(id);
  }

  // Only the server knows the hash of a plan, and specs has those of earlier plans too. learnHash asks once for each plan.
  // Without an answer the button stays, and the next time that the session is shown asks again.
  async function learnHash({ id, plan, specs, revisions }) {
    const state = stateOf(id);
    const signature = signatureOf({ plan });
    if (!plan || !revisions || !Object.keys(specs ?? {}).length || state.present.signature === signature) return;
    const present = { signature, hash: "" };
    state.present = present; // a late answer about another plan finds another one here
    try {
      const report = await readReadiness(id);
      if (signatureOf(report) === signature) present.hash = report.plan_sha256;
    } catch {
      // A click on the button says what is wrong.
    }
    if (state.present !== present) return;
    if (!present.hash) present.signature = "";
    else if (!specs[present.hash]) drawIfShown(id); // otherwise nothing looks different
  }

  // lacksSpec is true only if it is known that the plan that is shown has no specification.
  function lacksSpec() {
    const { signature, hash } = stateOf(shown.id).present;
    return hash !== "" && signature === signatureOf(shown) && !shown.specs?.[hash];
  }

  function show(session) {
    shown = session;
    if (!session) return;
    draw();
    learnHash(session);
  }

  // drawAssumptions leaves the line alone while it says the same, so that the link keeps the focus.
  function drawAssumptions() {
    const line = $("writespec-assumptions");
    const text = assumptionsText(unconfirmed(shown).length);
    const key = text && `${shown.id} ${text}`;
    if (key === assumptionsDrawn) return;
    assumptionsDrawn = key;
    line.hidden = !text;
    if (text) line.replaceChildren(`${text} `, makeLink(shown.id, "brief-title", "Go to the assumptions in the brief"));
    else line.textContent = ""; // it describes the button also while it is hidden
  }

  const drawIfShown = (id) => { if (shown?.id === id) draw(); };

  // work is the name of the list for the line.
  async function send(list, work) {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working || step.busy(id)) return;
    const signature = signatureOf(shown);
    Object.assign(state, { signature, working: "Ideamill is looking at the saved plan.", problems: [], done: [], halted: false });
    const ended = step.begin(id, work, () => {
      state.halted = true; // no further step begins
      return stopStep(id);
    });
    let failure = null;
    let ran = null; // the last step that came to its end
    draw();
    try {
      const { plan, plan_sha256: hash } = await readReadiness(id);
      if (signatureOf({ plan }) !== signature) throw new Error("Look at the plan again, then press the button: it was changed meanwhile.");
      for (const [i, one] of list.entries()) {
        if (state.halted) break;
        const name = `Step ${i + 1} of ${list.length} runs: ${one.name}.`;
        const tell = (text) => {
          state.working = `${name} ${text}`;
          drawIfShown(id);
        };
        state.stop = one.stop ?? null;
        tell("This can take many minutes.");
        const { done, problem } = (await one.run(await readSession(id), hash, tell)) ?? {};
        ran = one;
        if (done) state.done.push(done);
        if (problem) state.problems.push(problem);
      }
      if (state.problems.length) failure = new Error(state.problems.join(" "));
    } catch (error) {
      failure = error;
      state.problems.push(error.message);
    }
    state.stop = null;
    ended(failure);
    let newer = null;
    try {
      newer = await readSession(id); // it has what the steps stored, also those before an error
      state.signature = signatureOf(newer);
      state.working = "";
      if (shown?.id === id) changed(newer); // calls show
    } catch (error) {
      state.working = "";
      state.problems.push(error.message);
    }
    drawIfShown(id);
    if (newer && ran && ran.stop === stopImproving && !state.halted) improved(newer);
  }

  // elsewhere returns the improvement that another page started, or null.
  function elsewhere() {
    const work = step.now(shown.id);
    return work?.name === "improve" && !stateOf(shown.id).working ? work : null;
  }

  async function stop() {
    const { id } = shown;
    const state = stateOf(id);
    if (elsewhere()) {
      await step.stop(stopImproving);
      return;
    }
    if (!state.stop) return;
    try {
      await state.stop(id);
    } catch (error) {
      state.problems.push(error.message);
      drawIfShown(id);
    }
  }

  function draw() {
    $("writespec").hidden = !shown.plan;
    if (!shown.plan) return;
    const state = stateOf(shown.id);
    const current = state.signature === signatureOf(shown); // what was said about another plan is over
    const other = elsewhere();
    write("writespec-open", beforeWriting(openQuestions(shown).length));
    drawAssumptions();
    // The button stays enabled for the focus; it does nothing while a step runs.
    for (const name of ["writespec-send", "writespec-improve"]) {
      if (state.working || step.busy(shown.id)) $(name).setAttribute("aria-disabled", "true");
      else $(name).removeAttribute("aria-disabled");
    }
    $("writespec-improve").hidden = !shown.revisions || !Object.keys(shown.specs ?? {}).length || lacksSpec();
    $("writespec-stop").hidden = !state.stop && !other;
    const told = current && state.done.length > 0;
    write("writespec-ended", state.working || told || other ? "" : endedText(shown));
    const round = other ? `The specification is being improved. ${other.improving ? progressText(other.improving) : ""}`.trim() : "";
    write("writespec-working", state.working || round || (current ? state.done.join(" ") : ""));
    write("writespec-problem", current ? state.problems.join(" ") : "");
  }

  $("writespec-send").addEventListener("click", () => send(list, "specification"));
  $("writespec-improve").addEventListener("click", () => send([improvementAlone], "improve"));
  $("writespec-stop").addEventListener("click", stop);
  step.listen(drawIfShown);

  return { show };
}
