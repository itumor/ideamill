// What became of the published tickets. The page asks when a session is opened and every 5 minutes
// while it is open. When GitHub does not answer, the last known states stay with their time.
import { isOnGitHub, issueAddress, issueName, nameOf } from "./plan.mjs";
import { lookAtProgress } from "./sessions.mjs";

export const lookEvery = 5 * 60 * 1000;

const words = {
  waiting: "waits", building: "is being built", review: "in review", merged: "merged", stuck: "stuck",
};
const causes = {
  gone: "its issue is no longer in the repo", closed: "its issue was closed without a merge",
  refused: "its pull request was closed without a merge", given_up: "the factory stopped",
};

// A key comes from a model and can be a word such as "constructor".
export const entry = (map, key) => (map && Object.hasOwn(map, key) ? map[key] : undefined);

const plannedKeys = ({ plan }) => (plan ? [...plan.epics, ...plan.tickets].map(({ key }) => key) : []);

// numbersOf returns the published issues of the present plan as one text, "" without any.
// The progress is read only from GitHub, so a project on GitLab or in Jira has none to look at.
function numbersOf(session) {
  if (!isOnGitHub(session.repo)) return "";
  const found = plannedKeys(session).map((key) => [key, entry(session.issues, key)?.number]).filter(([, number]) => number > 0);
  return found.length ? JSON.stringify([session.repo, found]) : "";
}

// newerOf returns for each key the entry of the later look.
export function newerOf(a, b) {
  const newer = { ...a };
  for (const [key, one] of Object.entries(b ?? {})) {
    const other = entry(newer, key);
    if (!other || Date.parse(one.read) >= Date.parse(other.read)) newer[key] = one;
  }
  return newer;
}

export function stateText(issue, known) {
  if (!issueAddress(issue)) return "has no issue yet";
  if (!known) return "not looked at yet";
  const cause = known.state === "stuck" ? entry(causes, known.cause) : undefined;
  return `${entry(words, known.state) ?? "unknown"}${cause ? `: ${cause}` : ""}`;
}

// isOver tells whether a ticket has the label of the factory or its issue is closed, as far as its progress says that. One
// that waits can have the label or not, so it does not count.
export const isOver = (known) => ["building", "review", "merged"].includes(known?.state) || (known?.state === "stuck" && known.cause === "closed");

// overviewOf returns the milestones of the plan with their epics and tickets, and how many tickets of each are
// merged. A ticket that a person left out for an old issue does not count.
export function overviewOf({ plan, issues, doubles }, progress) {
  const linkTo = (key) => {
    const issue = entry(issues, key);
    const address = issueAddress(issue);
    return address ? { text: `issue ${issueName(issue)}`, address } : null;
  };
  const ticketOf = (ticket) => {
    const issue = entry(issues, ticket.key);
    const known = issueAddress(issue) ? entry(progress, ticket.key) : undefined;
    const pull = known?.pull ? issueAddress({ repo: issue.repo, number: known.pull }).replace(/\/issues\/(\d+)$/, "/pull/$1") : "";
    return {
      name: nameOf(ticket), state: stateText(issue, known), merged: known?.state === "merged",
      links: [linkTo(ticket.key), pull ? { text: `pull request #${known.pull}`, address: pull } : null].filter(Boolean),
      reason: known?.reason ? { author: known.author || "The factory", text: known.reason } : null,
    };
  };
  const count = (tickets) => ({ done: tickets.filter(({ merged }) => merged).length, total: tickets.length });
  const wanted = plan.tickets.filter(({ key }) => entry(issues, key)?.number > 0 || entry(doubles, key)?.choice !== "leave");
  const epicOf = (epic, tickets) => {
    const shown = tickets.map(ticketOf);
    const gone = entry(progress, epic.key)?.cause === "gone";
    return { title: epic.key ? nameOf(epic) : epic.title, link: linkTo(epic.key), gone, tickets: shown, ...count(shown) };
  };
  const milestoneOf = (title, epics) => ({ title, epics, ...count(epics.flatMap(({ tickets }) => tickets)) });

  const epicsOf = (epics) => epics.map((epic) => epicOf(epic, wanted.filter((ticket) => ticket.epic === epic.key)));
  const parts = plan.milestones.map((milestone) => milestoneOf(nameOf(milestone), epicsOf(plan.epics.filter((epic) => epic.milestone === milestone.key))));
  // A plan can be saved with errors, and nothing of it may be missing here.
  const loose = epicsOf(plan.epics.filter((epic) => !plan.milestones.some(({ key }) => key === epic.milestone)));
  const orphans = wanted.filter((ticket) => !plan.epics.some(({ key }) => key === ticket.epic));
  if (orphans.length) loose.push(epicOf({ key: "", title: "Without an epic" }, orphans));
  if (loose.length) parts.push(milestoneOf("Without a milestone", loose));
  return parts;
}

export const countText = ({ done, total }) => (total ? `${done} of ${total} ${total === 1 ? "ticket" : "tickets"} merged` : "no tickets");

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

// startProgress returns show, which draws a session, or puts it away for null. learned gets the id of a session and the
// newest progress of it, each time that the page hears of some.
export function startProgress(learned = () => {}) {
  const states = new Map(); // id of a session -> what the page knows about its issues
  let shown = null;
  let timer = null;
  let drawn = ""; // what stands in progress-view
  let links = []; // the links in it

  function stateOf(id) {
    if (!states.has(id)) states.set(id, { progress: {}, looked: "", working: false, problem: "" });
    return states.get(id);
  }

  function show(session) {
    const opened = session?.id !== shown?.id;
    shown = session;
    if (opened) stop();
    if (!session) return;
    const state = stateOf(session.id);
    state.progress = newerOf(state.progress, session.progress);
    learned(session.id, state.progress);
    draw();
    const numbers = numbersOf(session);
    if (!numbers) {
      stop();
      return;
    }
    if (timer === null) {
      timer = setInterval(look, lookEvery);
      timer?.unref?.(); // in Node a timer would keep the tests alive
    }
    // Publishing brings one number after the other, so the page waits for its end.
    if (opened || (session.stage === "published" && state.looked !== numbers)) look();
  }

  function stop() {
    if (timer !== null) clearInterval(timer);
    timer = null;
  }

  async function look() {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working) return;
    Object.assign(state, { working: true, looked: numbersOf(shown) });
    draw();
    try {
      const answer = await lookAtProgress(id);
      state.progress = newerOf(state.progress, answer?.progress);
      learned(id, state.progress);
      state.problem = "";
    } catch (error) {
      state.problem = error.message;
    }
    state.working = false;
    if (shown?.id === id) draw();
  }

  function draw() {
    const there = numbersOf(shown) !== "";
    $("progress").hidden = !there;
    if (!there) return;
    const { progress, problem, working } = stateOf(shown.id);
    drawTime(progress, working);
    write("progress-problem", problem && `The states below are the last known ones. ${problem}`);
    drawView(overviewOf(shown, progress));
  }

  // drawTime names the oldest look, so that no state is older than the page says.
  function drawTime(progress, working) {
    const times = plannedKeys(shown).map((key) => entry(progress, key)?.read).filter(Boolean).sort((a, b) => Date.parse(a) - Date.parse(b));
    $("progress-time").hidden = !times.length;
    if (times.length) {
      $("progress-read").setAttribute("datetime", times[0]);
      write("progress-read", new Date(times[0]).toLocaleString());
    }
    write("progress-working", !times.length && working ? "Ideamill is asking GitHub what became of the tickets." : "");
  }

  function drawView(parts) {
    const now = JSON.stringify([shown.id, parts]);
    if (now === drawn) return; // keeps the focus on a link
    drawn = now;
    const focused = links.includes(document.activeElement) ? document.activeElement.getAttribute("href") : null;
    links = [];
    $("progress-view").replaceChildren(...parts.map((part) => {
      const section = make("section");
      section.append(make("h4", `${part.title}: ${countText(part)}`), ...part.epics.flatMap(drawEpic));
      return section;
    }));
    // The old link is gone, and the focus with it.
    if (focused) links.find((link) => link.getAttribute("href") === focused)?.focus({ preventScroll: true });
  }

  function drawEpic(epic) {
    const title = make("h5", `${epic.title}: ${countText(epic)}${epic.gone ? ". Its issue is no longer in the repo" : ""}`);
    if (epic.link) title.append(" – ", drawLink(epic.link));
    const list = make("ul");
    list.append(...epic.tickets.map(drawTicket));
    return epic.tickets.length ? [title, list] : [title];
  }

  function drawTicket({ name, state, links: found, reason }) {
    const item = make("li");
    item.append(make("span", `${name}: `), make("strong", state));
    for (const link of found) item.append(" – ", drawLink(link));
    if (reason) item.append(make("p", `${reason.author}: ${reason.text}`, "said"));
    return item;
  }

  function drawLink({ text, address }) {
    const link = make("a", text);
    link.setAttribute("href", address);
    link.setAttribute("target", "_blank"); // the page can hold edits that nobody saved
    link.setAttribute("rel", "noopener noreferrer");
    links.push(link);
    return link;
  }

  return { show };
}
