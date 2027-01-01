// Connects the page with the calls of sessions.mjs. The address names the open session,
// so a reload and the back button need no other memory.
import { startBacklog } from "./backlog.mjs";
import { startCode } from "./code.mjs";
import { startDesign } from "./design.mjs";
import { startDetails } from "./details.mjs";
import { startFeedback } from "./feedback.mjs";
import { startInterview } from "./interview.mjs";
import { startLessons } from "./lessons.mjs";
import { startNewRepo } from "./newrepo.mjs";
import { startNoRequirement } from "./norequirement.mjs";
import { startParts } from "./parts.mjs";
import { startPlan } from "./plan.mjs";
import { startProgress } from "./progress.mjs";
import { startPublish } from "./publish.mjs";
import { startQuality } from "./quality.mjs";
import { quickHash, quickID } from "./quick.mjs";
import { startQuick } from "./quickpage.mjs";
import { startRelease } from "./release.mjs";
import { startRepo } from "./repo.mjs";
import { startRequirements } from "./requirements.mjs";
import { startRevisions } from "./revisions.mjs";
import { startSettle } from "./settle.mjs";
import { startSpecification } from "./specification.mjs";
import { startStep } from "./step.mjs";
import { startTrace } from "./trace.mjs";
import { startWriteSpec } from "./writespec.mjs";
import { active, archived, backlogHash, changeSession, createSession, lessonsHash, listSessions, readSession, sessionHash, sessionID } from "./sessions.mjs";

const $ = (id) => document.getElementById(id);

let current = null; // the session that the page shows
let overview = null; // one of overviews, if the page shows it instead of a session
let opening = 0; // counts openings, so that a slow old answer does not win
let listing = 0; // the same for the list
let busy = false; // a change is on its way
const modes = new Map(); // id of a session -> the mode that is on its way to the server

const step = startStep(show); // the parts tell it what they start, and ask it what runs
// The interview has its own waiting, because the model needs minutes and a rename does not.
const interview = startInterview(show, step);
const repo = startRepo(show);
const plan = startPlan(show, step, (session) => settle.ask(session));
const settle = startSettle(show, step, plan.unsaved);
const code = startCode(show, step);
const writeSpec = startWriteSpec(show, undefined, step, (session) => settle.ask(session));
const requirements = startRequirements(show);
const details = startDetails(show);
const noRequirement = startNoRequirement(show);
const design = startDesign(show);
const publish = startPublish(show);
const newRepo = startNewRepo(show);
const release = startRelease(show);
const progress = startProgress(release.know); // what is given or finished is not offered again
const feedback = startFeedback(show, step);
const specification = startSpecification(show);
const trace = startTrace();
const quality = startQuality(show, step);
const revisions = startRevisions();
const parts = startParts();
const backlog = startBacklog(async (id) => {
  if (overview?.part === backlog) location.hash = sessionHash(id); // or the person went on to something else
  await refreshList();
});

// The pages about all sessions, by their address. Each has a section with its id, a title and a link in the navigation.
const overviews = {
  [backlogHash]: { id: "backlog", name: "Backlog", part: backlog },
  [lessonsHash]: { id: "lessons", name: "Rules", part: startLessons() },
  [quickHash()]: { id: "quick", name: "Quick start", part: startQuick(() => refreshList().catch((error) => say(error.message))) },
};

const quick = overviews[quickHash()]; // it has an address for each chat too

// show puts a session into the main area. For null that is the overview that the address names, or the welcome text.
function show(session) {
  // Keep a name that the person is typing, unless another session opens.
  const typing = session?.id === current?.id && $("rename-name").value !== current?.title;
  current = session;
  $("welcome").hidden = session !== null || overview !== null;
  for (const one of Object.values(overviews)) $(one.id).hidden = one !== overview;
  $("session").hidden = session === null;
  document.title = session ? `${session.title} - Ideamill` : overview ? `${overview.name} - Ideamill` : "Ideamill";
  if (session) {
    $("session-title").textContent = session.title;
    $("session-archived").hidden = !session.archived;
    $("archive").textContent = session.archived ? "Bring back" : "Archive";
    if (!typing) $("rename-name").value = session.title;
    $("mode").value = modeOf(session);
  }
  step.show(session);
  repo.show(session);
  interview.show(session);
  plan.show(session);
  settle.show(session);
  code.show(session);
  writeSpec.show(session);
  requirements.show(session);
  details.show(session);
  noRequirement.show(session);
  design.show(session);
  publish.show(session);
  newRepo.show(session);
  release.show(session);
  progress.show(session);
  feedback.show(session);
  specification.show(session);
  trace.show(session);
  quality.show(session);
  revisions.show(session);
  parts.show(session); // the last one, because it lists the parts that are shown
  markCurrent();
}

// modeOf returns the mode that the person chose last, also before the server has it.
const modeOf = (session) => modes.get(session.id) ?? (session.mode || "guided");

function markCurrent() {
  for (const one of Object.values(overviews)) {
    if (one === overview) $(`${one.id}-link`).setAttribute("aria-current", "page");
    else $(`${one.id}-link`).removeAttribute("aria-current");
  }
  for (const item of [...$("sessions").children, ...$("archived").children]) {
    const link = item.children[0];
    if (link.dataset.id === current?.id) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
}

function drawList(sessions) {
  const shown = active(sessions);
  const over = archived(sessions);
  drawLinks($("sessions"), shown);
  drawLinks($("archived"), over);
  quick.part.list(sessions);
  $("empty").textContent = sessions.length ? "All sessions are archived." : "No sessions yet.";
  $("empty").hidden = shown.length > 0;
  $("archived-show").textContent = `Show archived (${over.length})`;
  $("archived-show").hidden = over.length === 0;
  if (!over.length) showArchived(false);
  markCurrent();
}

function showArchived(open) {
  $("archived").hidden = !open;
  $("archived-show").setAttribute("aria-expanded", String(open));
}

// drawLinks fills one of the two lists with links to these sessions.
function drawLinks(list, sessions) {
  const focused = list.contains(document.activeElement) ? document.activeElement.dataset.id : null;
  const links = sessions.map((session) => {
    const link = document.createElement("a");
    link.href = sessionHash(session.id);
    link.dataset.id = session.id;
    const title = document.createElement("span");
    title.textContent = session.title;
    const date = document.createElement("time");
    date.dateTime = session.created;
    date.textContent = new Date(session.created).toLocaleDateString();
    link.append(title, " ", date);
    return link;
  });
  list.replaceChildren(...links.map((link) => {
    const item = document.createElement("li");
    item.append(link);
    return item;
  }));
  // The old link is gone, and the focus with it.
  if (focused) (links.find((link) => link.dataset.id === focused) ?? $("new-idea")).focus({ preventScroll: true });
}

async function refreshList() {
  const turn = ++listing;
  const sessions = await listSessions();
  if (turn === listing) drawList(sessions);
}

// openAddress shows the session or the overview that the address names.
async function openAddress() {
  const turn = ++opening;
  const id = sessionID(location.hash);
  quick.part.close(); // what is open now asks again by itself
  let session = null;
  let problem = "";
  if (id !== null) {
    try {
      await step.open(id);
      session = await readSession(id);
    } catch (error) {
      problem = error.message;
    }
  }
  if (turn !== opening) return;
  say(problem);
  overview = quickID(location.hash) === null ? overviews[location.hash] ?? null : quick;
  show(session);
  overview?.part.open();
}

function say(problem, done = "") {
  $("problem").textContent = problem;
  $("done").textContent = done;
}

// attempt runs one change at a time, draws the list again and shows what went wrong.
// The controls stay enabled meanwhile, because a disabled control loses the focus.
async function attempt(change) {
  if (busy) return;
  busy = true;
  say("");
  try {
    await change().finally(() => { busy = false; });
    await refreshList();
  } catch (error) {
    say(error.message);
  }
}

function showNewForm(open) {
  $("new-form").hidden = !open;
  $("new-idea").setAttribute("aria-expanded", String(open));
  if (open) $("new-name").focus();
  else {
    $("new-name").value = "";
    $("new-mode").value = "guided";
    $("new-idea").focus();
  }
}

// changeCurrent changes the open session. The person may open another one meanwhile.
async function changeCurrent(change, done) {
  const { id } = current;
  const session = await changeSession(id, change);
  if (current?.id === id) {
    if ("title" in change) $("rename-name").value = current.title; // the typed name is saved
    show(session);
    say("", done);
  }
}

// saveMode sends the chosen mode. With the arrow keys a list can change faster than the server
// answers, so the newest choice goes out after the one that is on its way.
async function saveMode() {
  const { id } = current;
  const running = modes.has(id);
  modes.set(id, $("mode").value);
  if (running) return;
  say("");
  try {
    let session;
    let sent;
    do {
      sent = modes.get(id);
      session = await changeSession(id, { mode: sent });
    } while (modes.get(id) !== sent);
    modes.delete(id);
    if (current?.id !== id) return;
    show(session);
    say("", `The next answer follows the mode ${sent}.`);
  } catch (error) {
    modes.delete(id);
    if (current?.id === id) $("mode").value = modeOf(current); // what the server still has
    say(error.message);
  }
}

$("archived-show").addEventListener("click", () => showArchived($("archived").hidden));
$("new-idea").addEventListener("click", () => showNewForm($("new-form").hidden));
$("new-cancel").addEventListener("click", () => showNewForm(false));
$("new-form").addEventListener("keydown", (event) => {
  if (event.key === "Escape") showNewForm(false);
});
$("new-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    const session = await createSession($("new-name").value, $("new-mode").value);
    showNewForm(false);
    location.hash = sessionHash(session.id); // opens it
  });
});
$("rename-form").addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(() => changeCurrent({ title: $("rename-name").value }, "The new name is saved."));
});
$("mode").addEventListener("change", saveMode);
$("archive").addEventListener("click", () => {
  const archived = !current.archived;
  attempt(() => changeCurrent({ archived }, archived ? "The session is archived." : "The session is back in the list."));
});

window.addEventListener("hashchange", async () => {
  await openAddress();
  if (overview === quick) {
    quick.part.focus();
    await refreshList().catch((error) => say(error.message));
    return;
  }
  // The way on starts at what has just opened, also for a screen reader.
  $(current ? "session-title" : overview ? `${overview.id}-title` : "welcome-title").focus();
});

// One after the other, so that opening does not wipe out an error of the list.
openAddress().then(refreshList).catch((error) => say(error.message));
