// Giving tickets to Proofmill in the page. This is the second approval: below a published plan
// the person chooses among the tickets that are ready, and the others show what is missing.
import { isOnGitHub, issueAddress, issueName, nameOf } from "./plan.mjs";
import { readReadiness, readSession, releaseTickets } from "./sessions.mjs";

// offerOf splits the tickets of a plan into those that can be chosen and those that show what
// is missing. Epics are in neither list. scores are those of the server.
export function offerOf(plan, scores) {
  const ready = [];
  const others = [];
  for (const ticket of plan.tickets) {
    const score = scores.find(({ key }) => key === ticket.key);
    if (score?.result === "ready") ready.push(ticket);
    else others.push({ ticket, result: score?.result ?? "not checked", missing: (score?.problems ?? []).map(({ text }) => text) });
  }
  return { ready, others };
}

// outcomeOf returns the lists of what became of the chosen tickets.
export function outcomeOf(report, plan) {
  const names = new Map(plan.tickets.map((ticket) => [ticket.key, nameOf(ticket)]));
  const name = (key) => names.get(key) ?? key;
  const plain = ({ key }) => ({ key, text: name(key) });
  const held = ({ key, blockers, reason }) => ({
    key, text: `${name(key)}: ${blockers.length ? `it waits for ${blockers.map(name).join(" and ")}, not released yet` : reason}`,
  });
  return [
    ["Given to Proofmill", report.released.map(plain)],
    ["Left alone, because Proofmill has them already or they are closed", report.already.map(plain)],
    ["Not released", report.not_released.map(held)],
  ].filter(([, items]) => items.length).map(([title, items]) => ({ title, items }));
}

const signatureOf = ({ repo, plan }) => JSON.stringify([repo, plan]);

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

function section(title, items) {
  const part = make("section");
  const list = make("ul");
  list.append(...items);
  part.append(make("h4", title), list);
  return part;
}

// startRelease connects the controls. changed gets a newer session after an error. The
// result's show draws a session, or puts it away for null.
export function startRelease(changed) {
  const states = new Map(); // id of a session -> what the page knows about releasing it
  let shown = null;
  let drawn = null; // the offer that stands in release-view
  let drawnReport = null; // the report that stands in release-result

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        offer: null, // {signature, hash, ready, others, chosen}; chosen is a Set of keys
        loading: "", // the signature that is being read
        report: null, // what became of the tickets of the offer
        working: false, problem: "", done: "",
        loadProblem: "", // why the offer could not be read
      });
    }
    return states.get(id);
  }

  const isOpen = (id) => shown?.id === id;
  // Proofmill works only with GitHub, so a project on GitLab or in Jira gets no offer.
  const isPublished = (session) => Boolean(session?.plan) && session.stage === "published" && isOnGitHub(session.repo);

  // offerFor returns the offer if it belongs to the present plan and repo.
  function offerFor(session) {
    const { offer } = stateOf(session.id);
    return offer?.signature === signatureOf(session) ? offer : null;
  }

  function show(session) {
    shown = session;
    if (!session) return;
    draw();
    if (isPublished(session) && !offerFor(session)) load(session);
  }

  // load reads which tickets are ready.
  async function load(session) {
    const state = stateOf(session.id);
    const signature = signatureOf(session);
    if (state.loading === signature) return;
    Object.assign(state, { loading: signature, offer: null, report: null, problem: "", loadProblem: "", done: "" });
    draw();
    let offer = null;
    let problem = "";
    try {
      const { plan, plan_sha256: hash, scores } = await readReadiness(session.id);
      if (signatureOf({ repo: session.repo, plan }) !== signature) throw new Error("Load the page again: the plan was changed meanwhile.");
      const { ready, others } = offerOf(plan, scores);
      offer = { signature, hash, ready, others, chosen: new Set(ready.map(({ key }) => key)) };
    } catch (error) {
      problem = error.message;
    }
    if (state.loading !== signature) return; // a newer plan is being read
    Object.assign(state, { loading: "", offer, loadProblem: problem });
    if (isOpen(session.id)) draw();
  }

  async function send() {
    const session = shown;
    const { id, repo } = session;
    const state = stateOf(id);
    if (state.working || state.loading) return;
    const offer = offerFor(session);
    if (!offer) {
      load(session); // reading failed before, so the person gets another try
      return;
    }
    const keys = offer.ready.map(({ key }) => key).filter((key) => offer.chosen.has(key));
    if (!keys.length) {
      Object.assign(state, { problem: "Choose at least one ticket that is ready.", done: "" });
      draw();
      return;
    }
    Object.assign(state, { working: true, problem: "", done: "", report: null });
    draw();
    try {
      const report = await releaseTickets(id, offer.hash, repo, keys);
      if (state.offer === offer) { // not after the plan was changed meanwhile
        const n = report.released.length;
        const held = report.not_released.length;
        state.report = report;
        state.done = `${n} ${n === 1 ? "ticket was" : "tickets were"} given to Proofmill.${held ? ` ${held} ${held === 1 ? "was" : "were"} not released: see why below.` : ""}`;
      }
    } catch (error) {
      state.problem = error.message;
      try {
        const newer = await readSession(id); // the plan or the repo can have changed elsewhere
        state.working = false;
        if (isOpen(id)) changed(newer); // calls show, and that load for a new plan
        state.problem = error.message;
      } catch { /* the first problem says what to do */ }
    }
    state.working = false;
    if (isOpen(id)) draw();
  }

  function draw() {
    $("release").hidden = !isPublished(shown);
    if (!isPublished(shown)) return;
    const state = stateOf(shown.id);
    const offer = offerFor(shown);
    drawOffer(state, offer);
    const report = offer ? state.report : null;
    if (report !== drawnReport) {
      drawnReport = report;
      $("release-result").replaceChildren(...(report ? outcomeOf(report, shown.plan) : []).map(({ title, items }) => section(title, items.map(drawItem))));
    }
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working || state.loading || offer?.ready.length === 0) $("release-send").setAttribute("aria-disabled", "true");
    else $("release-send").removeAttribute("aria-disabled");
    let working = state.done;
    if (state.loading) working = "Ideamill is looking which tickets are ready.";
    if (state.working) working = "Ideamill is setting the labels on GitHub. This takes a few seconds for each ticket.";
    write("release-working", working);
    write("release-problem", [state.problem, state.loadProblem].filter(Boolean).join(" "));
  }

  // drawOffer builds the lists once for each offer, so that the focus stays on a box.
  function drawOffer(state, offer) {
    if (offer === drawn) return;
    drawn = offer;
    const parts = [];
    if (offer) {
      const group = make("fieldset");
      group.append(make("legend", "Tickets that are ready"));
      if (!offer.ready.length) group.append(make("p", "No ticket is ready yet.", "empty"));
      group.append(...offer.ready.map((ticket) => {
        const label = make("label", "", "choice");
        const box = make("input");
        box.setAttribute("type", "checkbox");
        box.checked = offer.chosen.has(ticket.key);
        box.addEventListener("change", () => {
          if (box.checked) offer.chosen.add(ticket.key);
          else offer.chosen.delete(ticket.key);
        });
        label.append(box, make("span", nameOf(ticket)));
        return label;
      }));
      parts.push(group);
      if (offer.others.length) {
        parts.push(section("Tickets that are not ready, and what is missing", offer.others.map(({ ticket, result, missing }) => {
          const item = make("li", `${nameOf(ticket)}: ${result}`, "said");
          const list = make("ul");
          list.append(...missing.map((text) => make("li", text, "said")));
          item.append(list);
          return item;
        })));
      }
    }
    $("release-view").replaceChildren(...parts);
  }

  function drawItem({ key, text }) {
    const item = make("li", text, "said");
    const issue = shown.issues?.[key];
    const address = issueAddress(issue);
    if (!address) return item;
    const link = make("a", `issue ${issueName(issue)}`);
    link.setAttribute("href", address);
    link.setAttribute("target", "_blank"); // the page can hold edits that nobody saved
    link.setAttribute("rel", "noopener noreferrer");
    item.append(" – ", link);
    return item;
  }

  $("release-send").addEventListener("click", send);

  return { show };
}
