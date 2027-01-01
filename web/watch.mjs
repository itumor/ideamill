// The looks by itself on the page Backlog: the settings of each repo, the log and the button that stops everything.
import { readWatch, saveWatch, sessionHash, stopWatch } from "./sessions.mjs";

const results = {
  working: "Looking now", done: "Done", full: "Not asked: enough proposals wait for you", failed: "Failed",
  stopped: "Stopped by you", interrupted: "Interrupted: Ideamill ended",
};
const refresh = 5000; // milliseconds between two readings while a look runs

const count = (n, one, many) => `${n} ${n === 1 ? one : many}`;
const time = (text) => new Date(text).toLocaleString();

// statusOf says in one line what happens with a repo.
export function statusOf(repo, now = new Date()) {
  if (!repo.on) return `${repo.repo}: off`;
  const next = new Date(repo.next) <= now ? "the next look is due now" : `the next look is on ${time(repo.next)}`;
  return [
    `${repo.repo}: every ${repo.every}`, next, `${repo.used} of ${count(repo.calls, "call", "calls")} to the model today`,
    `at most ${count(repo.open, "open proposal", "open proposals")}`, `publishing by itself is ${repo.publish ? "on" : "off"}`,
  ].join(" · ");
}

// summaryOf says in one line how a look ended, what it cost and how much it found.
// While a look runs and has found nothing, it is not known yet whether there is something new.
export const summaryOf = (entry) => [
  time(entry.started), entry.repo, results[entry.result] ?? entry.result, count(entry.calls, "call to the model", "calls to the model"),
  ...(entry.found.length ? [count(entry.found.length, "proposal", "proposals")] : entry.result === "working" ? [] : ["nothing new"]),
].join(" · ");

// foundText says what became of a proposal.
export function foundText({ title, outcome, why }) {
  if (outcome === "published") return `${title}: published by itself`;
  if (outcome === "left") return `${title}: left for you. ${why}`;
  return title;
}

// settingsOf reads the values of the form, or returns a sentence that says what is wrong. The server checks them again.
export function settingsOf({ repo, on, every, calls, open, publish }) {
  const whole = (text) => (/^\d+$/.test(text.trim()) ? Number(text) : 0);
  const settings = { repo, on, every, calls: whole(calls), open: whole(open), publish };
  if (settings.calls < 1 || settings.calls > 200) return "Write how many calls to the model a day may cost: 1 to 200.";
  if (settings.open < 1 || settings.open > 50) return "Write how many proposals may wait for you: 1 to 50.";
  return settings;
}

// lastEnd says when the newest look that has ended did so. One look runs at a time, and the log has the newest first.
const lastEnd = (state) => state.log.find(({ ended }) => ended)?.ended;

const $ = (id) => document.getElementById(id);

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

// startWatch connects the controls. found is called when a look has ended. The result's open reads the state.
export function startWatch(found) {
  let state = null; // null until it was read
  let turn = 0; // counts calls, so that a slow old answer does not win
  let saving = null; // the promise of a save that is on its way
  let typing = false; // the form has changes that were not saved
  let timer = null;

  function say(problem, news = "") {
    $("watch-problem").textContent = problem;
    $("watch-news").textContent = news;
  }

  // ask runs a call and shows its answer. It returns whether that went well.
  async function ask(call, news) {
    const mine = ++turn;
    clearTimeout(timer);
    try {
      const answer = await call();
      if (mine !== turn) return true;
      // A look can also begin and end between two readings. Then only the log tells it.
      const ended = state && ((state.working && !answer.working) || lastEnd(answer) !== lastEnd(state));
      state = answer;
      draw();
      if (news !== undefined) say("", news);
      if (ended) found();
    } catch (error) {
      if (mine === turn) say(error.message);
      return false;
    }
    follow();
    return true;
  }

  // follow reads the state again while a look runs or is about to start, as long as the page shows it.
  function follow() {
    clearTimeout(timer);
    const soon = state.repos.some((repo) => repo.on && new Date(repo.next) <= new Date());
    if (!state.working && !soon) return;
    timer = setTimeout(() => { if (!$("backlog").hidden) ask(readWatch); }, refresh);
    timer.unref?.(); // a test outside of a browser does not wait for it
  }

  function draw() {
    drawRepos();
    $("watch-form").hidden = state.repos.length === 0;
    $("watch-none").hidden = state.repos.length > 0;
    $("watch-repos").replaceChildren(...state.repos.map((repo) => make("li", statusOf(repo))));
    $("watch-log").replaceChildren(...state.log.map(drawEntry));
    $("watch-log-none").hidden = state.log.length > 0;
    if (!typing) fill();
  }

  function drawRepos() {
    const chosen = $("watch-repo").value;
    const names = state.repos.map(({ repo }) => repo);
    const drawn = [...$("watch-repo").children];
    if (names.length === drawn.length && names.every((name, i) => drawn[i].getAttribute("value") === name)) return;
    $("watch-repo").replaceChildren(...names.map((name) => {
      const option = make("option", name);
      option.setAttribute("value", name);
      return option;
    }));
    if (!names.includes(chosen)) typing = false;
    $("watch-repo").value = names.includes(chosen) ? chosen : names[0] ?? "";
  }

  // fill puts the stored settings of the chosen repo into the form.
  function fill() {
    typing = false;
    const repo = state?.repos.find((one) => one.repo === $("watch-repo").value);
    if (!repo) return;
    $("watch-on").checked = repo.on;
    $("watch-every").value = repo.every;
    $("watch-calls").value = String(repo.calls);
    $("watch-open").value = String(repo.open);
    $("watch-publish").checked = repo.publish;
  }

  function drawEntry(entry) {
    const item = make("li", summaryOf(entry));
    if (entry.problem) item.append(make("p", entry.problem));
    if (entry.found.length === 0) return item;
    const list = make("ul");
    list.append(...entry.found.map((one) => {
      const line = make("li", foundText(one));
      if (one.session) {
        const link = make("a", `Open the session of ${one.title}`);
        link.href = sessionHash(one.session);
        line.append(" ", link);
      }
      return line;
    }));
    item.append(list);
    return item;
  }

  function save() {
    if (saving) return;
    const settings = settingsOf({
      repo: $("watch-repo").value, on: $("watch-on").checked, every: $("watch-every").value,
      calls: $("watch-calls").value, open: $("watch-open").value, publish: $("watch-publish").checked,
    });
    if (typeof settings === "string") {
      say(settings);
      return;
    }
    $("watch-save").setAttribute("aria-disabled", "true");
    say("");
    typing = false; // what is typed from here on is new
    saving = ask(() => saveWatch(settings), `The settings of ${settings.repo} are saved.`).then((good) => {
      if (!good) typing = true;
      saving = null;
      $("watch-save").removeAttribute("aria-disabled");
    });
  }

  // stop does not wait for a save that is on its way. That could turn something on after the stop, so it stops again then.
  async function stop() {
    const before = saving;
    const news = "Everything is stopped. Nothing is looked at or published by itself until you turn it on again.";
    say("");
    await ask(stopWatch, news);
    if (before) {
      await before;
      await ask(stopWatch, news);
    }
    fill();
  }

  for (const id of ["watch-on", "watch-every", "watch-calls", "watch-open", "watch-publish"]) {
    for (const type of ["input", "change"]) $(id).addEventListener(type, () => { typing = true; });
  }
  $("watch-repo").addEventListener("change", fill);
  $("watch-form").addEventListener("submit", (event) => {
    event.preventDefault();
    save();
  });
  $("watch-stop").addEventListener("click", stop);

  return { open: () => { say(""); return ask(readWatch); } };
}
