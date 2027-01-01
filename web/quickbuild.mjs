// The second decision of a Quick start: once the issues exist, the card offers to give the tickets that are ready to Proofmill,
// and then says what became of them. Nothing is given away before the button is pressed. The rules of the offer are those of
// release.mjs, and the server checks all of them again.
import { leftOutOf } from "./doubles.mjs";
import { isOnGitHub, issueAddress, nameOf } from "./plan.mjs";
import { make } from "./planchanges.mjs";
import { entry, lookEvery, newerOf, stateText } from "./progress.mjs";
import { offerOf, outcomeOf } from "./release.mjs";
import { lookAtProgress, releaseTickets } from "./sessions.mjs";

const count = (n, one, more) => `${n} ${n === 1 ? one : more}`;

// Proofmill works only with GitHub, and only for a plan that is published.
const isOffered = ({ session, report, target }) => Boolean(report?.plan) && session?.stage === "published" && Boolean(target?.repo) && isOnGitHub(target.repo);

// listsOf returns {ready, others, given} of offerOf for the tickets that were not left out for an old issue. sent has the keys
// that were given while the page was open: one that waits for another ticket looks in its progress as if nobody gave it.
export function listsOf({ session, report }, progress, sent = new Set()) {
  const leftOut = leftOutOf(session);
  const tickets = report.plan.tickets.filter(({ key }) => issueAddress(entry(session.issues, key)) || !leftOut.has(key));
  const { ready, others, given } = offerOf({ tickets }, report.scores ?? [], progress);
  const isSent = ({ key }) => sent.has(key) && (entry(progress, key)?.state ?? "waiting") === "waiting";
  return {
    ready: ready.filter((ticket) => !isSent(ticket)),
    others: others.filter(({ ticket }) => !isSent(ticket)),
    given: tickets.filter((ticket) => given.includes(ticket) || isSent(ticket)),
  };
}

// offerText says how many tickets are ready and how many are not.
export function offerText({ ready, others, given }) {
  const open = ready.length ? `${count(ready.length, "ticket is", "tickets are")} ready to be built.` : `No ${given.length ? "other " : ""}ticket is ready to be built.`;
  return others.length ? `${open} ${count(others.length, "is", "are")} not ready.` : open;
}

// reasonText names a ticket that is not ready and why.
export const reasonText = ({ ticket, result, missing }) => `${nameOf(ticket)}: ${missing.join("; ") || result}`;

// statesOf returns {key, text} for what became of each ticket, or nothing while Proofmill has none. One that is not ready and
// only waits is left out, because it waits for the person.
export function statesOf({ session, report }, progress, lists) {
  const known = (ticket) => entry(progress, ticket.key);
  const held = new Set(lists.others.map(({ ticket }) => ticket.key));
  const moved = (ticket) => (known(ticket)?.state ?? "waiting") !== "waiting";
  const all = report.plan.tickets.filter((ticket) => issueAddress(entry(session.issues, ticket.key)));
  if (!lists.given.length && !all.some(moved)) return [];
  return all.filter((ticket) => moved(ticket) || !held.has(ticket.key)).map((ticket) => {
    const { state, reason, author } = known(ticket) ?? {};
    const why = state === "stuck" && reason ? `. ${author || "The factory"}: ${reason}` : "";
    return { key: ticket.key, text: `${nameOf(ticket)}: ${stateText(entry(session.issues, ticket.key), known(ticket))}${why}` };
  });
}

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text;
}

// startQuickBuild returns the part for roadmappage.mjs. reload(id) reads the chat again; announce gives a sentence to screen
// readers. A view is {session, report, target}, as the card shows them.
export function startQuickBuild({ reload, announce }) {
  const states = new Map(); // id of a session -> what this part knows
  let shown = null; // the view of the chat that is open, or null
  let timer = null;
  const drawn = new Map(); // id of a place -> the lists in it

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        signature: "", // the plan and the repo to which the next five belong
        sent: new Set(), report: null, done: "", problem: "", releasing: false,
        progress: {}, looking: false, again: false,
        lookProblem: "", // why the last look failed
      });
    }
    return states.get(id);
  }

  const isOpen = (id) => shown?.session.id === id;

  // open begins with a chat. Only here the page looks at once: right after publishing there is nothing to see yet.
  function open(view) {
    const isNew = !isOpen(view.session.id);
    shown = view;
    update(view);
    if (isNew && isOffered(view)) look(view.session.id);
  }

  // update takes a newer view of the chat that is open.
  function update(view) {
    if (!shown || !isOpen(view.session?.id)) return; // a card that could not be read has no session
    shown = view;
    const state = stateOf(view.session.id);
    const signature = JSON.stringify([view.report?.plan_sha256, view.target?.repo]);
    if (view.report && state.signature !== signature) Object.assign(state, { signature, sent: new Set(), report: null, done: "", problem: "" });
    state.progress = newerOf(state.progress, view.session.progress);
    if (!isOffered(view)) stop();
    else if (timer === null) {
      timer = setInterval(() => look(shown.session.id), lookEvery);
      timer?.unref?.(); // in Node a timer would keep the tests alive
    }
    draw();
  }

  function stop() {
    if (timer !== null) clearInterval(timer);
    timer = null;
  }

  // leave ends the looking.
  function leave() {
    stop();
    shown = null;
    $("quick-build").hidden = true;
  }

  const textsOf = (view, { progress, sent }) => new Map(statesOf(view, progress, listsOf(view, progress, sent)).map(({ key, text }) => [key, text]));

  // look asks what became of the tickets. quiet is set after a press, whose own sentence must not be cut off.
  async function look(id, quiet = false) {
    const state = stateOf(id);
    if (state.looking) {
      state.again ||= quiet; // the look that runs can be older than the press
      return;
    }
    state.looking = true;
    const before = textsOf(shown, state);
    try {
      const answer = await lookAtProgress(id);
      state.progress = newerOf(state.progress, answer?.progress);
      state.lookProblem = "";
    } catch (error) {
      state.lookProblem = error.message;
    }
    const { again } = state;
    Object.assign(state, { looking: false, again: false });
    if (!isOpen(id) || !isOffered(shown)) return;
    draw();
    const news = [...textsOf(shown, state)].filter(([key, text]) => before.has(key) && before.get(key) !== text).map(([, text]) => `${text}.`);
    if (news.length && !quiet && !again && !state.releasing) announce(news.join(" "));
    if (again) look(id, true);
  }

  // release is the second decision. It gives exactly the tickets that the card calls ready.
  async function release() {
    if (!shown || !isOffered(shown)) return;
    const { session: { id }, report: { plan_sha256: hash }, target: { repo } } = shown;
    const state = stateOf(id);
    if (state.releasing) return;
    const keys = listsOf(shown, state.progress, state.sent).ready.map(({ key }) => key);
    if (!keys.length) return;
    const { signature } = state;
    Object.assign(state, { releasing: true, report: null, done: "", problem: "" });
    draw();
    announce($("quick-build-state").textContent);
    let began = true; // the labels of some tickets can be set
    try {
      const report = await releaseTickets(id, hash, repo, keys);
      if (state.signature === signature) { // not after the plan was changed meanwhile
        const held = report.not_released.length;
        state.report = report;
        state.sent = new Set([...state.sent, ...[...report.released, ...report.already].map(({ key }) => key)]);
        state.done = `${count(report.released.length, "ticket was", "tickets were")} given to Proofmill.${held ? ` ${count(held, "was", "were")} not released: see why below.` : ""}`;
      }
    } catch (error) {
      began = !(error.status < 500);
      if (isOpen(id)) await reload(id); // the plan or the repo can have changed elsewhere
      state.problem = error.message;
    }
    state.releasing = false;
    if (!isOpen(id)) return;
    draw();
    announce(state.problem || state.done);
    if (began && isOffered(shown)) look(id, true);
  }

  function draw() {
    const offered = isOffered(shown);
    const button = $("quick-build-send");
    const focused = document.activeElement === button;
    $("quick-build").hidden = !offered;
    if (!offered) return;
    const state = stateOf(shown.session.id);
    const { progress, sent, releasing, report } = state;
    const lists = listsOf(shown, progress, sent);
    write("quick-build-ready", offerText(lists));
    drawLists("quick-build-others", [{ title: "Not ready yet, and why", items: lists.others.map((one) => ({ text: reasonText(one) })) }]);
    write("quick-build-state", releasing ? "Ideamill is setting the labels on GitHub. This takes a few seconds for each ticket." : state.done);
    write("quick-build-problem", state.problem);
    // What was given stands among the states, with what became of it.
    drawLists("quick-build-result", report ? outcomeOf({ ...report, released: [], already: [] }, shown.report.plan) : []);
    drawLists("quick-build-progress", [{ title: "What became of the tickets", items: statesOf(shown, progress, lists) }]);
    write("quick-build-look", state.lookProblem && `Ideamill could not look at the tickets, so it shows what it knew last. ${state.lookProblem}`);
    // The button stays enabled for the focus; it does nothing while a call runs.
    button.hidden = !lists.ready.length;
    if (releasing) button.setAttribute("aria-disabled", "true");
    else button.removeAttribute("aria-disabled");
    if (focused && button.hidden) $("quick-build-title").focus();
  }

  function drawLists(id, lists) {
    const filled = lists.filter(({ items }) => items.length);
    const now = JSON.stringify(filled);
    if (drawn.get(id) === now) return;
    drawn.set(id, now);
    $(id).replaceChildren(...filled.flatMap(({ title, items }) => {
      const list = make("ul");
      list.append(...items.map(({ text }) => make("li", text, "said")));
      return [make("h5", title), list];
    }));
  }

  $("quick-build-send").addEventListener("click", release);

  return { open, update, leave };
}
