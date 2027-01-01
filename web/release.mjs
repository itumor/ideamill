// Giving tickets to Proofmill in the page. This is the second approval: below a published plan
// the person chooses among the tickets that are ready, and the others show what is missing. The server gives no ticket away
// before the whole specification is ready, so until then the page offers none and says what is missing first.
import { plainWords } from "./interview.mjs";
import { isOnGitHub, issueAddress, issueName, nameOf } from "./plan.mjs";
import { entry, isOver, stateText } from "./progress.mjs";
import { makeLink, placeOf, signatureOf as gateOf } from "./quality.mjs";
import { readQuality, readReadiness, readSession, releaseTickets } from "./sessions.mjs";
import { openQuestions, openText } from "./settle.mjs";

// offerOf splits the tickets of a plan into those that can be chosen and those that show what
// is missing. Epics are in neither list. scores are those of the server. With a progress, by the key of a ticket, those that
// Proofmill has already or that are finished are only in a third list, given.
export function offerOf(plan, scores, progress) {
  const ready = [];
  const others = [];
  const given = [];
  for (const ticket of plan.tickets) {
    if (isOver(entry(progress, ticket.key))) {
      given.push(ticket);
      continue;
    }
    const score = scores.find(({ key }) => key === ticket.key);
    if (score?.result === "ready") ready.push(ticket);
    else others.push({ ticket, result: score?.result ?? "not checked", missing: (score?.problems ?? []).map(({ text }) => text) });
  }
  return progress ? { ready, others, given } : { ready, others };
}

// missingOf returns what is missing first for the whole specification, or null if it is ready: {title, name, text, more}, with
// the id of the title to go to, the name of the place and how many reasons there are beside this one. checks are the mandatory
// ones of readQuality. A server that sends none still looks itself before it gives a ticket away.
export function missingOf(session, checks = []) {
  const reasons = checks.filter(({ ok }) => !ok).flatMap(({ name, text, reasons: all }) =>
    (all?.length ? all : [{ place: "Quality", text: `This is not so yet: ${text}.` }]).map((reason) => ({ check: name, reason })));
  if (!reasons.length) return null;
  const [{ check, reason }] = reasons;
  const title = placeOf(session, check, reason);
  if (title !== "settle-title") return { title, name: reason.place, text: plainWords(reason.text), more: reasons.length - 1 };
  const open = openQuestions(session).length;
  const others = reasons.filter((one) => placeOf(session, one.check, one.reason) !== title).length;
  return { title, name: "Still to decide", text: openText(open), more: others };
}

const withoutSpec = { title: "writespec-title", name: "Requirements", text: "Write the specification, then approve and publish the plan again: the plan has none.", more: 0 };

// answerHere stands behind an open question in the chat of a Quick start, where a message is the answer.
export const answerHere = "Answer it here in the chat.";

// answerText is the same advice behind n open questions at once.
export const answerText = (n) => (n === 1 ? answerHere : "Answer them here in the chat.");

// readMissing asks what is missing first for the whole specification, for the card of a Quick start: {text, more} as of missingOf,
// or null if it is ready. It never throws: while the answer cannot be read there is {text, more, unread: true}, because then
// nobody knows whether a ticket is ready.
export async function readMissing(session) {
  try {
    const { checks } = await readQuality(session.id);
    const failed = (checks ?? []).filter(({ ok }) => !ok);
    if (failed[0]?.name !== "open") return missingOf(session, checks);
    // missingOf leads to places of the long page. In the chat every open question is answered in the same way.
    const [open, ...others] = failed.map(({ reasons }) => reasons?.length || 1);
    return { text: `${openText(open)} ${answerText(open)}`, more: others.reduce((sum, n) => sum + n, 0) };
  } catch (error) {
    // A server always sends specs, also without any. One that does not knows nothing of specifications, so the tickets alone count.
    if (error.status === 404) return session.specs ? withoutSpec : null;
    return { text: `Ideamill could not read whether the specification is ready. ${error.message}`, more: 0, unread: true };
  }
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
  let drawn = {}; // {offer, over}: the offer that stands in release-view, and the text of what else decides how it looks
  let drawnReport = null; // the report that stands in release-result

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        offer: null, // {signature, hash, plan, scores, chosen}; chosen is a Set of keys
        progress: null, // what became of the tickets, by their keys
        loading: "", // the signature that is being read
        report: null, // what became of the tickets of the offer
        working: false, problem: "", done: "",
        loadProblem: "", // why the offer could not be read
        gate: null, // {signature, missing}: what missingOf says about the specification as it was then
        asking: "", // the signature of the gate that is being read
        gateProblem: "", // why it could not be read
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

  // gateFor returns the gate if it is about the session as it is now.
  function gateFor(session) {
    const { gate } = stateOf(session.id);
    return gate?.signature === gateOf(session) ? gate : null;
  }

  function show(session) {
    shown = session;
    if (!session) return;
    draw();
    if (isPublished(session)) loadWhatLacks(session);
  }

  function loadWhatLacks(session) {
    if (!offerFor(session)) load(session);
    if (!gateFor(session)) loadGate(session);
  }

  // loadGate reads whether the whole specification is ready.
  async function loadGate(session) {
    const state = stateOf(session.id);
    const signature = gateOf(session);
    if (state.asking === signature) return;
    Object.assign(state, { asking: signature, gate: null, gateProblem: "" });
    draw();
    let gate = null;
    let problem = "";
    try {
      const { checks } = await readQuality(session.id);
      gate = { signature, missing: missingOf(session, checks) };
    } catch (error) {
      if (error.status === 404) gate = { signature, missing: withoutSpec };
      else problem = error.message;
    }
    if (state.asking !== signature) return; // a newer one is being read
    Object.assign(state, { asking: "", gate, gateProblem: problem });
    if (isOpen(session.id)) draw();
  }

  // know gets the newest progress of a session. The offer follows it without another question to the server.
  function know(id, progress) {
    stateOf(id).progress = progress;
    if (isOpen(id)) draw();
  }

  const listsOf = ({ progress }, { plan, scores }) => offerOf(plan, scores, progress ?? {});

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
      offer = { signature, hash, plan, scores, chosen: new Set(offerOf(plan, scores).ready.map(({ key }) => key)) };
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
    if (state.working || state.loading || state.asking) return;
    const offer = offerFor(session);
    const gate = gateFor(session);
    if (!offer || !gate) {
      loadWhatLacks(session); // reading failed before, so the person gets another try
      return;
    }
    if (gate.missing) {
      Object.assign(state, { problem: "Correct first what is missing: the specification is not ready.", done: "" });
      draw();
      return;
    }
    const keys = listsOf(state, offer).ready.map(({ key }) => key).filter((key) => offer.chosen.has(key));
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
      if (error.status === 409) state.gate = null; // the specification can be another one than this page knows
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
    const gate = gateFor(shown);
    const lists = offer && gate && listsOf(state, offer);
    drawOffer(state, lists ? offer : null, lists, gate?.missing);
    const report = offer ? state.report : null;
    if (report !== drawnReport) {
      drawnReport = report;
      $("release-result").replaceChildren(...(report ? outcomeOf(report, shown.plan) : []).map(({ title, items }) => section(title, items.map(drawItem))));
    }
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working || state.loading || state.asking || gate?.missing || lists?.ready.length === 0) $("release-send").setAttribute("aria-disabled", "true");
    else $("release-send").removeAttribute("aria-disabled");
    let working = state.done;
    if (state.loading || state.asking) working = "Ideamill is looking which tickets are ready.";
    if (state.working) working = "Ideamill is setting the labels on GitHub. This takes a few seconds for each ticket.";
    write("release-working", working);
    write("release-problem", [...new Set([state.problem, state.loadProblem, state.gateProblem])].filter(Boolean).join(" "));
  }

  // drawOffer builds the lists again only for another offer, other given tickets or something else that is missing, so that the
  // focus stays on a box.
  function drawOffer(state, offer, lists, missing) {
    const given = (lists?.given ?? []).map((ticket) => ({
      key: ticket.key, text: `${nameOf(ticket)}: ${stateText(shown.issues?.[ticket.key], entry(state.progress, ticket.key))}`,
    }));
    const over = JSON.stringify([given, missing]);
    if (offer === drawn.offer && over === drawn.over) return;
    const inside = offer === drawn.offer && $("release-view").contains(document.activeElement);
    const focused = inside ? document.activeElement.dataset.key : undefined;
    drawn = { offer, over };
    const parts = [];
    const boxes = new Map(); // key of a ticket -> its box
    if (offer && missing) {
      parts.push(...drawMissing(missing));
    } else if (offer) {
      const group = make("fieldset");
      group.append(make("legend", "Tickets that are ready"));
      if (!lists.ready.length) group.append(make("p", given.length ? "No other ticket is ready." : "No ticket is ready yet.", "empty"));
      group.append(...lists.ready.map((ticket) => {
        const label = make("label", "", "choice");
        const box = make("input");
        box.setAttribute("type", "checkbox");
        box.dataset.key = ticket.key;
        boxes.set(ticket.key, box);
        box.checked = offer.chosen.has(ticket.key);
        box.addEventListener("change", () => {
          if (box.checked) offer.chosen.add(ticket.key);
          else offer.chosen.delete(ticket.key);
        });
        label.append(box, make("span", nameOf(ticket)));
        return label;
      }));
      parts.push(group);
      if (lists.others.length) {
        parts.push(section("Tickets that are not ready, and what is missing", lists.others.map(({ ticket, result, missing }) => {
          const item = make("li", `${nameOf(ticket)}: ${result}`, "said");
          const list = make("ul");
          list.append(...missing.map((text) => make("li", text, "said")));
          item.append(list);
          return item;
        })));
      }
    }
    if (given.length) parts.push(section("Given already or finished", given.map(drawItem)));
    $("release-view").replaceChildren(...parts);
    // The old box or link is gone, and the focus with it.
    if (inside) (boxes.get(focused) ?? $("release-send")).focus({ preventScroll: true });
  }

  function drawMissing({ title, name, text, more }) {
    const first = make("p", "Missing first: ", "said");
    first.append(makeLink(shown.id, title, name), `: ${text}`);
    const parts = [make("p", "No ticket can be built yet, because the specification as a whole is not ready."), first];
    if (more) {
      const rest = make("p", `After that ${more === 1 ? "1 more thing is" : `${more} more things are`} missing. See `);
      rest.append(makeLink(shown.id, "quality-title", "Quality"), ".");
      parts.push(rest);
    }
    return parts;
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

  return { show, know };
}
