// What Ideamill does for the open idea: one line with its name, the time since it began and "Stop". It shows a step that
// this page started, and one that goes on in the server after the page was loaded again or that another page started.
// Only for the second kind the page asks the server, and only while something runs and the page is visible.
import { readImproving, readSession, readStep, stopRun, stopStep } from "./sessions.mjs";

export const askEvery = 2000; // ms

const nothingStored = "Nothing of it was stored.";

// The names of GET /api/sessions/{id}/step, and "specification" for the list of steps that this page runs one after the
// other. doing follows "Ideamill is", and stopped says what is left after a stop. result is the field of a session
// that the step changes when it gets to its end.
const works = {
  interview: { doing: "answering your message", stopped: nothingStored, result: "messages" },
  plan: { doing: "making the plan", stopped: nothingStored, result: "plan" },
  settle: { doing: "working on the open questions", stopped: nothingStored, result: "settled" },
  code: { doing: "reading the code", stopped: nothingStored, result: "code" },
  assumptions: { doing: "checking the assumptions", stopped: nothingStored, result: "checks" },
  requirements: { doing: "writing the requirements", stopped: nothingStored, result: "specs" },
  design: { doing: "writing the technical design", stopped: nothingStored, result: "specs" },
  review: { doing: "reviewing the specification", stopped: nothingStored, result: "reviews" },
  improve: { doing: "improving the specification", stopped: "The best specification so far was kept." },
  specification: { doing: "writing the specification", stopped: "What was finished before is kept." },
  quick: { doing: "going through all steps of Quick start", stopped: "What was finished before is kept." },
  feedback: { doing: "reading your feedback", stopped: nothingStored },
  changes: { doing: "working on changes of the plan", stopped: nothingStored },
};
const unnamed = { doing: "working for this idea", stopped: "" };
const workOf = (name) => (Object.hasOwn(works, name) ? works[name] : unnamed);
const atStart = (text) => text.charAt(0).toUpperCase() + text.slice(1);

export const beginText = (name) => `Ideamill is ${workOf(name).doing}.`;
export const endText = (name) => `${atStart(workOf(name).doing)} has ended.`;
export const stoppedText = (name) => `${atStart(workOf(name).doing)} was stopped. ${workOf(name).stopped}`.trim();

// timeText writes how long something runs. The clocks of page and server can differ a little, so it is never below 0.
export function timeText(ms) {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.floor(seconds / 60);
  return minutes < 60 ? `${minutes} min ${seconds % 60} s` : `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
}

// endedByItself tells whether a step was done before the stop reached it: a step that is stopped stores no result, and an
// improvement notes that it was stopped. The answer of the stop does not say it, because running is false in both cases.
function endedByItself(name, before, after) {
  if (name === "improve") {
    return Object.entries(after.revisions ?? {}).some(([key, one]) => one.stop !== "stopped" && JSON.stringify(one) !== JSON.stringify(before?.revisions?.[key]));
  }
  const { result } = workOf(name);
  return result !== undefined && JSON.stringify(after[result]) !== JSON.stringify(before?.[result]);
}

// stoppedHere stands for the answer of a call that the page gave up.
export const stoppedHere = "You stopped this, so nothing of it was stored.";

// The server ends feedback and changes of the plan only with their request, so another page cannot stop them.
const stopOf = (name) => {
  if (["", "feedback", "changes"].includes(name)) return null;
  return name === "quick" ? stopRun : stopStep;
};

// noStep is for a part that works without the line.
export const noStep = { shows: false, begin: () => () => {}, now: () => null, busy: () => false, waits: () => true, listen() {}, stop() {} };

const isHidden = () => document.visibilityState === "hidden";
const isSame = (a, b) => a.name === b.name && Object.is(a.began, b.began);

// startStep connects the line. changed gets the session after a step of the server has ended, while that session is open.
export function startStep(changed) {
  const at = Object.fromEntries(["step", "step-name", "step-time", "step-stop", "step-news", "step-problem"].map((id) => [id, document.getElementById(id)]));
  const states = new Map(); // id of a session -> what the page knows about its step
  const listeners = [];
  let shown = null; // id of the open session
  let current = null; // the open session as the page has it
  let asking = null; // the timer of the next question
  let clock = null; // the timer that writes the time
  let turn = 0; // counts the questions, so that a slow old answer does not win

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        own: null, // the step that this page started: {name, began, stop, stopped}
        // What the server said: the same with improving, how far an improvement is. With guess it is not known whether
        // something runs or ran: the next answer says it.
        seen: null,
        stopping: false, // the call that stops is on its way
        news: "", quiet: true, // quiet: only a screen reader gets the news, because the page shows the same elsewhere
        problem: "",
      });
    }
    return states.get(id);
  }

  // now returns what runs for a session as far as the page knows, or null.
  function now(id) {
    const { own, seen } = stateOf(id);
    return own ?? (seen?.guess ? null : seen);
  }

  function say(state, news, quiet) {
    Object.assign(state, { news, quiet });
  }

  // begin shows a step of this page. stop(id) ends it; null means that nothing can. The function that it returns must be
  // called at the end, with the error if there was one.
  function begin(id, name, stop = stopOf(name) ?? stopStep) {
    const state = stateOf(id);
    const mine = { name, began: Date.now(), stop, stopped: false };
    Object.assign(state, { own: mine, seen: null, problem: "" });
    say(state, beginText(name), true);
    tell(id);
    return (error = null) => {
      if (state.own !== mine) return;
      state.own = null;
      // Without an error a single step was done before the stop, and the server answers 409 to one that was stopped.
      const cut = ["specification", "improve"].includes(name) || (error !== null && (!error.status || error.status === 409));
      const stopped = mine.stopped && cut;
      say(state, stopped ? stoppedText(name) : endText(name), !stopped);
      // After a refusal something else works, and after a lost answer the step perhaps goes on.
      const ask = error !== null && !stopped && (!error.status || error.status === 409);
      if (ask) state.seen = { guess: true };
      tell(id);
      if (ask && id === shown) look(id);
    };
  }

  function tell(id) {
    if (id !== shown) return;
    draw();
    for (const listener of listeners) listener(id);
  }

  // ask returns {seen, problem} as the server says it.
  async function ask(id) {
    const answer = await readStep(id);
    const problem = typeof answer?.problem === "string" ? answer.problem : "";
    if (answer?.running !== true) return { seen: null, problem };
    const seen = { name: answer.name ?? "", began: Date.parse(answer.began), stop: stopOf(answer.name ?? ""), stopped: false, improving: null };
    if (seen.name === "improve") seen.improving = await readImproving(id).catch(() => null);
    return { seen, problem };
  }

  // open asks before the session is read: what ends in between is in the session then.
  async function open(id) {
    const state = stateOf(id);
    if (state.own) return;
    if (isHidden()) {
      state.seen = { guess: true };
      return;
    }
    try {
      const { seen, problem } = await ask(id);
      if (state.own) return;
      state.seen = seen;
      if (problem) state.problem = problem;
      if (seen) say(state, beginText(seen.name), true);
    } catch {
      // Reading the session says what is wrong.
    }
  }

  // look asks once, and again later while something runs.
  async function look(id) {
    clearTimeout(asking);
    if (id !== shown || isHidden()) return;
    const mine = ++turn;
    const state = stateOf(id);
    let session = null;
    try {
      const { seen, problem } = await ask(id);
      if (problem) state.problem = problem; // it is said only once
      const last = state.seen;
      if (mine !== turn || state.own || !last) {
        if (problem) tell(id);
        return;
      }
      if (seen && !last.guess && isSame(seen, last)) {
        seen.stopped = last.stopped;
        seen.improving ??= last.improving;
      } else {
        session = await readSession(id); // the result of the last step
        if (mine !== turn || state.own) return;
        if (seen) {
          state.problem = problem;
          say(state, beginText(seen.name), true);
        } else if (!last.guess) {
          const stopped = last.stopped && !endedByItself(last.name, current, session);
          say(state, problem ? "" : stopped ? stoppedText(last.name) : endText(last.name), false);
        }
      }
      state.seen = seen;
    } catch (error) {
      if (mine !== turn) return;
      if (error.status === 404) state.seen = null;
      // Otherwise the next question may work.
    }
    if (session && id === shown) changed(session); // calls show
    tell(id);
    plan(id);
  }

  function plan(id) {
    clearTimeout(asking);
    const { own, seen } = stateOf(id);
    if (own || !seen || id !== shown || isHidden()) return;
    asking = setTimeout(() => look(id), askEvery);
    asking?.unref?.(); // in Node a timer would keep the tests alive
  }

  // stop ends what runs for the open session, with call instead of the usual one.
  async function stop(call) {
    const id = shown;
    const state = stateOf(id);
    const work = now(id);
    const end = call ?? work?.stop;
    if (!end || state.stopping) return;
    Object.assign(state, { stopping: true, problem: "" });
    work.stopped = true;
    tell(id);
    try {
      await end(id);
    } catch (error) {
      work.stopped = false;
      state.problem = error.message;
    }
    state.stopping = false;
    const same = state.seen && !state.seen.guess && isSame(state.seen, work);
    if (same) state.seen.stopped = work.stopped; // an answer in between made it anew
    tell(id);
    if (same) look(id);
  }

  function show(session) {
    const id = session?.id ?? null;
    current = session;
    if (id !== shown) {
      clearTimeout(asking);
      turn++;
      if (shown !== null) Object.assign(stateOf(shown), { news: "", problem: "" }); // said once
      shown = id;
      if (id !== null) plan(id);
    }
    draw();
  }

  function write(id, text) {
    if (at[id].textContent !== text) at[id].textContent = text; // or a screen reader says it again
  }

  function draw() {
    const work = shown === null ? null : now(shown);
    const { news, quiet, problem, stopping } = shown === null ? { news: "", quiet: true, problem: "" } : stateOf(shown);
    const focused = document.activeElement === at["step-stop"];
    at.step.hidden = !work;
    at["step-stop"].hidden = !work?.stop;
    if (focused && !work?.stop) document.getElementById("session-title").focus(); // or the focus is lost
    write("step-name", work ? (work.stopped ? `Ideamill is stopping: ${workOf(work.name).doing}.` : beginText(work.name)) : "");
    if (stopping) at["step-stop"].setAttribute("aria-disabled", "true"); // stays enabled for the focus
    else at["step-stop"].removeAttribute("aria-disabled");
    at["step-news"].className = quiet ? "spoken" : "";
    write("step-news", news);
    write("step-problem", problem);
    drawTime();
    if (work && clock === null) {
      clock = setInterval(drawTime, 1000);
      clock?.unref?.(); // as above
    } else if (!work && clock !== null) {
      clearInterval(clock);
      clock = null;
    }
  }

  // The time stands outside of the news, so a screen reader does not say each second.
  function drawTime() {
    const work = shown === null ? null : now(shown);
    write("step-time", work && !Number.isNaN(work.began) ? `Running for ${timeText(Date.now() - work.began)}` : "");
  }

  at["step-stop"].addEventListener("click", () => stop());
  document.addEventListener?.("visibilitychange", () => {
    if (!isHidden() && shown !== null && !stateOf(shown).own && stateOf(shown).seen) look(shown);
  });

  return {
    shows: true, // the parts hide their own sentence while the line shows their step
    open, show, begin, now, stop,
    // busy tells whether the server would refuse another step.
    busy: (id) => now(id) !== null,
    // waits also counts while the page does not know yet whether something runs.
    waits: (id) => stateOf(id).own !== null || stateOf(id).seen !== null,
    // listen calls the listener with the id of the open session whenever something about its step changed.
    listen: (listener) => listeners.push(listener),
  };
}
