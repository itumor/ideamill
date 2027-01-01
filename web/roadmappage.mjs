// The card at the end of a Quick start: the roadmap, and one button that approves exactly this plan and creates its issues.
// The rules are in roadmap.mjs. Nothing is approved or written before the button is pressed. What can follow is in quickbuild.mjs.
import { startDecisions, withLack } from "./decisions.mjs";
import { doublesOf, drawDoubles } from "./doubles.mjs";
import { choicesTitle, smallChoices, titledPoint } from "./interview.mjs";
import { begunText, contentsOf, nameFrom, nameProblem, unfinishedOf, wantedOf } from "./newrepo.mjs";
import { make } from "./planchanges.mjs";
import { isAtEnd } from "./quick.mjs";
import { startQuickBuild } from "./quickbuild.mjs";
import { answerHere, readMissing } from "./release.mjs";
import { repoIn } from "./repo.mjs";
import { assumptionsOf, buttonText, canHaveNewRepo, choicesOf, earlierCardOf, issuesText, leftAlone, markOf, openPointsOf, readyText, roadmapOf, stateText, surpriseOf, targetText } from "./roadmap.mjs";
import { approvePlan, chooseDouble, createRepo, publishPlan, readNewRepo, readOpenSpec, readReadiness, readRepo, readSession } from "./sessions.mjs";

const lookEvery = 2000; // milliseconds between two looks at how many issues exist
const newFields = ["owner", "name", "visibility", "license"]; // of a new repo

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text;
}

function disable(button, on) {
  if (on) button.setAttribute("aria-disabled", "true");
  else button.removeAttribute("aria-disabled");
}

// hashesOf names exactly the plan and the specification that an approval covers.
const hashesOf = ({ plan_sha256: plan, spec_sha256: spec }) => JSON.stringify([plan, spec]);

function setLink(link, address) {
  link.setAttribute("href", address);
  link.setAttribute("target", "_blank");
  link.setAttribute("rel", "noopener noreferrer");
}

// viewOf returns the parts of a card that belong to the plan and the brief. withMark(element, {key, title}) names an epic or a
// ticket in element. The present card gets ids, because an id stands once in a page, and says how an open question is answered and which
// tickets are not ready. groups is same_questions of the session, and notes is its point_notes; an earlier card has neither. With missing the specification as a whole is not ready, and so is no ticket.
// choices has the small choices of the session, which stand apart from the assumptions. With decided "Your decisions" shows the
// open points, so they do not stand here too.
function viewOf(brief, { plan, waves, scores }, withMark, { present, missing = null, groups = {}, notes = {}, choices = [], decided = false }) {
  const ready = new Map((scores ?? []).map(({ key, result }) => [key, result === "ready"]));
  const parts = roadmapOf(plan, waves).map(({ title, goal, epics }) => {
    const part = make("section");
    part.append(make("h4", title ? `Milestone: ${title}` : "Without a milestone"));
    if (goal) part.append(make("p", goal));
    for (const epic of epics) {
      const list = make("ol");
      list.append(...epic.tickets.map((ticket) => {
        const item = withMark(make("li"), ticket);
        if (present && (missing || ready.get(ticket.key) === false)) item.append(make("small", " not ready yet"));
        return item;
      }));
      part.append(withMark(make("h5", "Epic: "), epic), list);
    }
    return part;
  });

  for (const [id, title, entries] of [
    ["roadmap-assumptions", "What Ideamill assumed", assumptionsOf(brief, choices)],
    ["roadmap-choices", choicesTitle, choicesOf(brief, choices)],
  ]) {
    if (!entries.length) continue;
    const part = make("section");
    const list = make("ul");
    list.append(...entries.map(({ text, why }) => {
      const item = make("li", text);
      if (why) item.append(make("small", ` Why: ${why}`));
      return item;
    }));
    if (present) part.setAttribute("id", id);
    part.append(make("h4", title), list);
    parts.push(part);
  }
  const points = decided ? [] : openPointsOf(brief, plan, groups, notes);
  if (points.length) {
    const part = make("section");
    const list = make("ul");
    list.append(...points.map(({ text, title, tickets }) => {
      const item = make("li", titledPoint(title, text));
      if (tickets.length) item.append(make("small", ` In: ${tickets.join("; ")}`));
      if (present) item.append(make("small", ` ${answerHere}`));
      return item;
    }));
    if (present) part.setAttribute("id", "roadmap-open");
    part.append(
      make("h4", "What only you can decide"),
      make("p", "Such as money, law, personal data and access. A ticket with such a point is not ready to be built until you have decided. Its issue can be created all the same."),
      list,
    );
    parts.push(part);
  }
  return parts;
}

// drawEarlier returns an earlier card from what was stored of it. Its button is off for good. Whether the specification as a whole
// was ready is not stored, so the card says of no ticket whether it is ready: the points of the tickets alone do not tell.
// choices has the small choices of the session, because the stored card has them among its assumptions.
export function drawEarlier(stored, choices = []) {
  const { session, brief, report, button: name } = earlierCardOf(stored);
  const card = make("section", "", "earlier-card");
  const withMark = (element, { key, title }) => {
    element.append(title?.trim() || key);
    const found = markOf(key, session);
    if (!found) return element;
    const link = make(found.address ? "a" : "span", found.text);
    if (found.address) setLink(link, found.address);
    element.append(" – ", link);
    return element;
  };
  const button = make("button", name);
  button.setAttribute("type", "button");
  button.setAttribute("disabled", "");
  card.setAttribute("aria-label", "Earlier card");
  card.append(
    make("h3", "Earlier roadmap"), make("p", "Only the newest card says which tickets can be built."), ...viewOf(brief, report, withMark, { present: false, choices }),
    make("p", "You wrote a message after this card, so it can no longer create anything."), button,
  );
  return card;
}

// withoutDecided returns the brief without the assumptions that stand under "Your decisions".
function withoutDecided(brief, decisions, statements) {
  if (!decisions?.assumptions.length) return brief;
  const decided = new Set(decisions.assumptions.map(({ id }) => statements?.[id]?.text));
  return { ...brief, assumptions: (brief?.assumptions ?? []).filter((text) => !decided.has(text)) };
}

// startRoadmap returns the card for quickpage.mjs. reload(id) reads the chat again and calls show; announce gives a sentence to
// screen readers. accept(id, view, words) sends the decisions of the card and goes on with the run in the chat.
export function startRoadmap({ reload, announce, accept }) {
  const states = new Map(); // id of a session -> what the card knows
  let shown = null; // id of the session in the card, or null while it is hidden
  let drawn = ""; // what stands in roadmap-view
  let marks = new Map(); // key of an epic or a ticket -> {place, said}: where its issue stands
  let asked = null; // the question that stands in the card, and the choices that it shows
  let choices = []; // the buttons of the question
  const decisions = startDecisions({ accept, reload, announce });
  const build = startQuickBuild({ reload, announce, improve: decisions.improve });

  const isOpen = (id) => shown === id;

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        session: null, report: null, target: null, // what the card shows
        decisions: null, // what the person has to decide, as the server sent it, or null if it sends nothing of that
        missing: null, // what the specification as a whole still needs before a ticket can be built, or null
        typed: null, // the values of the form for a new repo, or null before the first look
        owner: "", // "asked" while the server looks who owns the token, then "known"
        ownerProblem: "", // why nobody knows
        wrote: false, // the present press reached the tracker, so something can exist
        working: "", // approve, create, look, send, choose, repo or files while a call runs
        asking: null, // {doubles, open, dry} while the card asks once more
        problem: "", done: "",
        unread: "", // why the card could not be read
        turn: 0, // counts readings, so that a slow old answer does not win
      });
    }
    return states.get(id);
  }

  // show draws the card for a run that is ready, and hides it otherwise. The plan comes with its hash from one reading, and
  // only what was drawn from it is ever approved. It returns {session, report, missing, decisions} as they were drawn just now, or null if
  // there is no card, it could not be read, or a later call took over.
  async function show(session, run) {
    if (!session?.plan || run?.state !== "ready") {
      leave();
      shown = null;
      $("roadmap").hidden = true;
      decisions.show("", null);
      return null;
    }
    const { id } = session;
    const state = stateOf(id);
    shown = id;
    const turn = ++state.turn;
    const reading = readMissing(session); // at the same time; it never throws
    let report = null;
    let problem = "";
    try {
      report = await readReadiness(id);
    } catch (error) {
      problem = error.message;
    }
    const missing = withLack(await reading, run.decisions);
    if (turn !== state.turn) return null;
    if (report) {
      // A question belongs to the plan and the repo for which it was asked.
      if (state.report && (hashesOf(report) !== hashesOf(state.report) || run.target?.repo !== state.target.repo)) Object.assign(state, { asking: null, problem: "", done: "" });
      Object.assign(state, { session, report, missing, decisions: run.decisions ?? null, target: run.target ?? { repo: session.repo ?? "" } });
    }
    state.unread = problem;
    if (!isOpen(id)) return null;
    if (report) build.open({ session, report, target: state.target, missing, decisions: state.decisions });
    draw();
    if (report) proposeOwner(id);
    return report && { session, report, missing, decisions: state.decisions };
  }

  // leave ends the looking when the person goes on to something else. A reading that still runs must not begin it again.
  function leave() {
    if (shown !== null) stateOf(shown).turn++;
    build.leave();
  }

  // wantedIn returns the new repo that the button would create: the one that was begun, or what stands in the form. It is
  // null if the session needs none.
  function wantedIn(state) {
    if (!canHaveNewRepo(state)) return null;
    state.typed ??= { owner: "", name: nameFrom(state.session.title), visibility: "private", license: "" };
    return unfinishedOf(state.session) ?? wantedOf(state.typed);
  }

  // proposeOwner puts the owner of the token into the form, unless the person wrote one. Without an answer the field stays empty.
  async function proposeOwner(id) {
    const state = stateOf(id);
    if (state.owner || !wantedIn(state) || unfinishedOf(state.session)) return;
    Object.assign(state, { owner: "asked", ownerProblem: "" });
    try {
      const { owner } = await readNewRepo(id);
      state.owner = "known";
      state.typed.owner ||= owner ?? "";
    } catch (error) {
      Object.assign(state, { owner: "", ownerProblem: error.message }); // the next look at the card asks again
    }
    if (isOpen(id)) draw();
  }

  function typing() {
    const state = stateOf(shown);
    if (state.working || !state.typed) return;
    state.typed = Object.fromEntries(newFields.map((field) => [field, $(`roadmap-new-${field}`).value]));
    draw();
  }

  // work runs one call at a time. The person may open another chat meanwhile. After an error the card is read again, because
  // the plan, the repo or the issues can be others now.
  async function work(kind, call) {
    const id = shown;
    const state = stateOf(id);
    if (state.working || !state.session) return;
    const before = hashesOf(state.report);
    Object.assign(state, { working: kind, problem: "", done: "", wrote: false });
    let refused = false;
    drawNews(id);
    try {
      await call(id, state);
      state.working = "";
    } catch (error) {
      const { wrote } = state; // then the repo or some issues can exist, and the server says what to do
      const creating = state.working === "create";
      if (isOpen(id)) await reload(id);
      const changed = !wrote && hashesOf(state.report) !== before;
      const problem = changed ? "The plan changed after this card was drawn, so this press created nothing. Look at the new card." : error.message.replace("“Go on”", "the button below");
      Object.assign(state, { working: "", asking: null, problem });
      // Nothing was begun, so the server refused these values, such as a name that is taken.
      refused = creating && error.status === 409 && wantedIn(state) && !unfinishedOf(state.session);
    }
    drawNews(id);
    if (refused && isOpen(id)) $("roadmap-new-name").focus();
  }

  function drawNews(id) {
    if (!isOpen(id)) return;
    draw();
    const { problem, unread, done, asking, working } = stateOf(id);
    const news = problem || unread || (asking && !working ? "One more question before anything is created." : "") || $("roadmap-state").textContent || done;
    if (news) announce(news);
  }

  // create is the one decision: it approves the plan and the specification of the card, creates the repo if the button names a
  // new one, makes a dry run, and creates the issues. If the dry run finds what the card did not show, it asks, and the next press is the answer.
  function create() {
    work("approve", async (id, state) => {
      const { report: { plan, plan_sha256: hash, spec_sha256: specHash } } = state;
      const wanted = wantedIn(state);
      if (!buttonText({ ...state, wanted })) return;
      let { target } = state;
      let { repo } = target;
      if (state.asking) {
        for (const { key, number } of state.asking.doubles) { // without a choice the ticket is created
          if (state.session.doubles?.[key]?.number === number) continue;
          state.session = await chooseDouble(id, { plan_sha256: hash, repo, key, number, choice: "create" });
        }
        if (state.asking.open) state.target = target = { ...target, public: true };
        state.asking = null;
      }
      state.session = await approvePlan(id, hash, specHash);
      if (wanted) { // after a break the same call goes on with the same repo
        Object.assign(state, { working: "create", wrote: true });
        drawNews(id);
        const made = await createRepo(id, hash, wanted);
        repo = made.repo;
        state.target = target = { repo, public: !made.private };
        state.session = { ...state.session, repo, new_repos: {} };
      }
      state.working = "look";
      drawNews(id);
      const dry = await publishPlan(id, hash, repo, true);
      const surprise = surpriseOf(dry, target, state.session);
      if (surprise) {
        state.asking = { ...surprise, dry, plan };
        state.working = "";
        if (isOpen(id)) {
          draw();
          $("roadmap-question-title").focus();
        }
        return;
      }
      Object.assign(state, { working: "send", wrote: true });
      drawNews(id);
      const stop = follow(id, state);
      let result;
      try {
        result = await publishPlan(id, hash, repo, false);
      } finally {
        stop();
      }
      state.done = leftAlone(result);
      state.session = await readSession(id);
      state.missing = withLack(await readMissing(state.session), state.decisions); // a ticket without an issue can have been what was missing
    });
  }

  // follow shows the issues that exist until the returned function is called.
  function follow(id, state) {
    let timer = null;
    let over = false;
    const next = () => { timer = setTimeout(look, lookEvery); };
    async function look() {
      try {
        const { issues } = await readSession(id);
        if (!over && JSON.stringify(issues) !== JSON.stringify(state.session.issues)) {
          state.session = { ...state.session, issues };
          drawNews(id);
        }
      } catch { /* the call that creates the issues says what is wrong */ }
      if (!over) next();
    }
    next();
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }

  // choose stores what the person wants for a ticket that looks like an old issue. Nothing goes to the tracker.
  function choose({ key, number }, choice) {
    work("choose", async (id, state) => {
      state.session = await chooseDouble(id, { plan_sha256: state.report.plan_sha256, repo: state.target.repo, key, number, choice });
    });
  }

  function pickRepo() {
    const name = repoIn($("roadmap-repo").value);
    if (!name) {
      const state = stateOf(shown);
      if (state.working) return;
      state.problem = "Write the repo first, as owner/name.";
      drawNews(shown);
      $("roadmap-repo").focus();
      return;
    }
    work("repo", async (id) => {
      await readRepo(id, name);
      if (isOpen(id)) await reload(id); // who can read it
    });
  }

  function download() {
    work("files", async (id) => {
      const address = URL.createObjectURL(await readOpenSpec(id));
      const link = make("a");
      link.setAttribute("href", address);
      link.setAttribute("download", `ideamill-${id}.zip`);
      link.click();
      setTimeout(() => URL.revokeObjectURL(address), 10_000); // the browser reads it after the click
    });
  }

  function draw() {
    const state = stateOf(shown);
    const { session, report, target, missing, working, asking } = state;
    const card = $("roadmap");
    const box = $("quick-scroll");
    const follow = card.hidden && isAtEnd(box);
    const busy = working !== "";
    write("roadmap-problem", state.problem || state.unread);
    for (const id of ["roadmap-ready", "roadmap-view", "roadmap-target", "roadmap-issues", "roadmap-files"]) $(id).hidden = !report;
    if (report) {
      drawView(session, report, missing, state.decisions);
      drawMarks(session);
      write("roadmap-ready", readyText(report, missing));
      write("roadmap-target", targetText(target));
      write("roadmap-issues", issuesText(state));
    }
    const errors = (report?.problems ?? []).map(({ text }) => text);
    write("roadmap-blocked", !report ? "" : errors.length ? `Correct the plan under Details first: ${errors.join("; ")}.` : target.problem ?? "");
    const begun = Object.keys(session?.issues ?? {}).length > 0; // then the repo cannot be another one
    $("roadmap-form").hidden = !report || begun || Boolean(target.repo && !target.problem);
    if (report && $("roadmap-repo").dataset.of !== shown) {
      $("roadmap-repo").dataset.of = shown;
      $("roadmap-repo").value = target.repo;
    }
    const wanted = wantedIn(state);
    drawNew(state, wanted);
    drawQuestion(state);
    decisions.show(shown, report ? state.decisions : null);
    build.update({ session, report, target, missing, decisions: state.decisions });
    write("roadmap-state", report ? stateText(state) : "");
    write("roadmap-done", state.done);

    const name = report ? buttonText({ ...state, wanted }) : "";
    const button = $("roadmap-create");
    const focused = document.activeElement === button;
    button.hidden = !name;
    if (name) write("roadmap-create", asking ? `Yes: ${name[0].toLowerCase()}${name.slice(1)}` : name);
    // The buttons stay enabled for the focus; they do nothing while a call runs.
    for (const one of [button, $("roadmap-pick"), $("roadmap-files"), ...choices]) disable(one, busy);
    card.hidden = false;
    if (focused && button.hidden) $("roadmap-title").focus();
    if (follow) card.scrollIntoView?.({ block: "start" }); // its beginning, because it can be longer than the window
  }

  // drawNew draws the form for a new repo, or the one that was begun, whose values cannot change any more.
  function drawNew({ session, typed, owner, ownerProblem, working }, wanted) {
    $("roadmap-new").hidden = !wanted;
    if (!wanted) return;
    const begun = unfinishedOf(session);
    $("roadmap-new-fields").hidden = Boolean(begun);
    for (const field of newFields) {
      const control = $(`roadmap-new-${field}`);
      if (control.value !== typed[field]) control.value = typed[field];
      control.disabled = working !== "";
    }
    const problem = nameProblem(wanted);
    write("roadmap-new-about", begun ? begunText(begun, "the button below") : contentsOf(wanted));
    write("roadmap-new-hint", !problem || owner === "asked" ? "" : [wanted.owner ? "" : ownerProblem, problem].filter(Boolean).join(" "));
  }

  // drawView draws what belongs to the plan and the brief. While they stay the same it is left alone, and with it the focus.
  function drawView(session, report, missing, decided) {
    const { id, same_questions: groups, point_notes: notes } = session;
    const brief = withoutDecided(session.brief, decided, session.statements);
    const choices = smallChoices(session);
    const { plan, waves, scores } = report;
    const now = JSON.stringify([id, brief, plan, waves, scores, Boolean(missing), groups, notes, choices, Boolean(decided)]);
    if (now === drawn) return;
    drawn = now;
    marks = new Map();
    $("roadmap-view").replaceChildren(...viewOf(brief, report, withMark, { present: true, missing, groups, notes, choices, decided: Boolean(decided) }));
  }

  function withMark(element, { key, title }) {
    const place = make("span");
    marks.set(key, { place, said: "" });
    element.append(title?.trim() || key, place);
    return element;
  }

  // drawMarks puts the link to its issue behind each epic and ticket. A link that did not change is not touched.
  function drawMarks(session) {
    for (const [key, mark] of marks) {
      const found = markOf(key, session);
      const said = JSON.stringify(found) ?? "";
      if (said === mark.said) continue;
      mark.said = said;
      if (!found) {
        mark.place.textContent = "";
        continue;
      }
      const link = make(found.address ? "a" : "span", found.text);
      if (found.address) setLink(link, found.address);
      mark.place.replaceChildren(" – ", link);
    }
  }

  function drawQuestion({ session, target, asking }) {
    const box = $("roadmap-question");
    box.hidden = !asking;
    if (!asking) {
      asked = null;
      choices = [];
      $("roadmap-doubles").replaceChildren();
      return;
    }
    write("roadmap-public", asking.open ? `The card did not say so before: the repo ${target.repo} is public, and everybody can read these issues.` : "");
    const doubles = asking.doubles.map((double) => ({ ...double, choice: session.doubles?.[double.key]?.number === double.number ? session.doubles[double.key].choice : "create" }));
    const now = JSON.stringify(doubles);
    if (asked === now) return;
    asked = now;
    const focused = $("roadmap-doubles").contains(document.activeElement) ? document.activeElement.dataset.double : undefined;
    const { section, buttons } = drawDoubles(doublesOf({ ...asking.dry, doubles }, asking.plan), choose);
    choices = buttons;
    $("roadmap-doubles").replaceChildren(...(doubles.length ? [section] : []));
    if (focused) buttons.find((button) => button.dataset.double === focused)?.focus();
  }

  $("roadmap-create").addEventListener("click", create);
  for (const field of newFields) $(`roadmap-new-${field}`).addEventListener("input", typing);
  $("roadmap-files").addEventListener("click", download);
  $("roadmap-form").addEventListener("submit", (event) => {
    event.preventDefault();
    pickRepo();
  });

  return { show, leave };
}
