// Publishing in the page: a dry run lists what will be created in the repo of the session, the
// person confirms, and the issues appear while Ideamill works. After a break it goes on.
import { doublesOf, drawDoubles, leftOutOf } from "./doubles.mjs";
import { canCreate, unfinishedOf } from "./newrepo.mjs";
import { isGitLab, isJira, issueAddress, issueName, nameOf, trackerOf } from "./plan.mjs";
import { chooseDouble, publishPlan, readReadiness, readSession } from "./sessions.mjs";

const pollEvery = 2000; // milliseconds between two looks at the progress

const count = (n, one, more) => `${n} ${n === 1 ? one : more}`;

// signatureOf tells apart what a dry run belongs to: exactly this repo and this plan.
const signatureOf = (repo, plan) => JSON.stringify([repo, plan]);

// progressOf counts the issues of the plan that have a number. A ticket that was left out gets none.
export function progressOf({ plan, issues, doubles }, report = null) {
  const leftOut = leftOutOf({ doubles }, report);
  const there = (key) => issues?.[key]?.number > 0;
  const keys = [...plan.epics, ...plan.tickets].map(({ key }) => key).filter((key) => there(key) || !leftOut.has(key));
  return { done: keys.filter(there).length, total: keys.length };
}

// isBroken reports whether publishing has begun and did not reach its end. An entry without
// a number is an issue of which nobody knows whether it was created.
const isBroken = ({ plan, stage, issues }) => stage !== "published" && [...plan.epics, ...plan.tickets].some(({ key }) => issues?.[key]);

const isApproved = ({ stage }) => stage === "approved" || stage === "published";


// readersOf says who can read the issues. A project on GitLab can also be internal, which is not public.
export function readersOf({ repo, public: open }) {
  if (open) return `The repo ${repo} is public: everybody can read the text of these issues.`;
  const text = `The repo ${repo} is not public: only people with access to it can read these issues.`;
  if (isJira(repo)) return `${text} In Jira that can be everybody with an account on the server.`;
  return isGitLab(repo) ? `${text} If its visibility is internal, that is everybody with an account on the server.` : text;
}

const hasWork = (report) => [report.created, report.updated, report.sub_issues, report.blocked_by].some((list) => list.length > 0);

// partsOf returns the lists of a report, of a dry run or of what was done. An item has a
// text, and the key of its issue if it is about one.
export function partsOf(report, plan) {
  const dry = report.dry_run;
  const names = new Map([...plan.epics, ...plan.tickets].map((one) => [one.key, nameOf(one)]));
  const name = (key) => names.get(key) ?? key;
  const epics = new Set(plan.epics.map(({ key }) => key));
  const issues = (list) => list.map((item) => ({ key: item.key, text: names.get(item.key) ?? nameOf(item) }));
  const link = ({ from, to, reason }) => {
    const text = epics.has(from) ? `${name(to)} belongs to the epic ${name(from)}` : `${name(from)} waits for ${name(to)}`;
    return { text: reason ? `${text}: ${reason}` : text };
  };
  // Before publishing these stand above the lists, with the buttons.
  const leftOut = dry ? [] : doublesOf(report, plan).filter(({ choice }) => choice === "leave");
  return [
    [dry ? "Epics to create" : "Created epics", issues(report.created.filter(({ key }) => epics.has(key)))],
    [dry ? "Tickets to create" : "Created tickets", issues(report.created.filter(({ key }) => !epics.has(key)))],
    [dry ? "Issues that get the new text of the plan" : "Issues with the new text of the plan", issues(report.updated)],
    [dry ? "Links to create" : "Created links", [...report.sub_issues, ...report.blocked_by].map(link)],
    ["Labels, created unless they are there", report.labels.map((text) => ({ text }))],
    ["Links that were not added", report.not_linked.map(link)],
    [`Left alone, because a person changed the text on ${trackerOf(report.repo)}`, issues(report.edited)],
    ["Left alone, because they are closed", issues(report.closed)],
    ["No longer in the repo, and not created again", issues(report.missing)],
    ["No longer in the plan, but their issues stay", issues(report.dropped)],
    ["Left out, as you chose", leftOut.map((double) => ({ text: `${double.name} ${double.like}: ${double.old}` }))],
  ].filter(([, items]) => items.length).map(([title, items]) => ({ title, items }));
}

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

// startPublish connects the controls. changed gets each newer session while it is open. The
// result's show draws a session, or puts it away for null.
export function startPublish(changed) {
  const states = new Map(); // id of a session -> what the page knows about publishing it
  let shown = null;
  let drawn = ""; // what stands in publish-view
  let choosing = []; // the buttons in it

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        look: null, // the last answer: {report, plan, signature}; a dry run, or what was done
        working: "", // "look", "choose" or "send" while a call runs
        problem: "", done: "",
      });
    }
    return states.get(id);
  }

  const isOpen = (id) => shown?.id === id;

  // lookOf returns the last answer if it belongs to the present plan and repo.
  function lookOf(session) {
    const { look } = stateOf(session.id);
    return look && isApproved(session) && look.signature === signatureOf(session.repo, session.plan) ? look : null;
  }

  // mayCreate: the dry run of exactly this plan and repo stands in the page, and with it who can read the text.
  function mayCreate(session) {
    const report = lookOf(session)?.report;
    return Boolean(report?.dry_run) && (hasWork(report) || session.stage !== "published");
  }

  function show(session) {
    shown = session;
    if (session) draw();
  }

  // work runs one call at a time. The person may open another session meanwhile.
  async function work(kind, call) {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working) return;
    Object.assign(state, { working: kind, problem: "", done: "" });
    draw();
    try {
      await call(id, state);
    } catch (error) {
      state.problem = error.message;
    }
    // What is there now, or what changed elsewhere. Not after a dry run or a choice that went well.
    if (kind === "send" || state.problem) {
      try {
        const session = await readSession(id);
        state.working = "";
        if (isOpen(id)) changed(session); // calls show
      } catch (error) {
        state.problem ||= error.message;
      }
    }
    state.working = "";
    if (isOpen(id)) draw();
  }

  function look() {
    work("look", async (id, state) => {
      const { repo } = shown;
      state.look = null;
      const { plan, plan_sha256: hash } = await readReadiness(id); // the hash belongs to this plan
      const report = await publishPlan(id, hash, repo, true);
      state.look = { report, plan, hash, signature: signatureOf(repo, plan) };
      if (!isOpen(id) || lookOf(shown)) return;
      state.look = null;
      throw new Error("Look at the plan and the repo, then look here again: they were changed meanwhile.");
    });
  }

  // choose stores what the person wants for one ticket and looks again. The lists stay in the page
  // meanwhile, and with them the focus. If anything fails they are not true any more.
  function choose({ key, number, choice: before }, choice) {
    const found = lookOf(shown);
    if (!found?.report.dry_run || choice === before) return;
    const { repo } = shown;
    const { hash, plan, signature } = found;
    work("choose", async (id, state) => {
      try {
        const { doubles } = await chooseDouble(id, { plan_sha256: hash, repo, key, number, choice });
        if (isOpen(id)) changed({ ...shown, doubles });
        const report = await publishPlan(id, hash, repo, true);
        state.look = { report, plan, hash, signature };
      } catch (error) {
        state.look = null;
        throw error;
      }
    });
  }

  function send() {
    const state = stateOf(shown.id);
    if (state.working || lookOf(shown)?.report.dry_run === false) return; // it is done, and a late click changes nothing
    if (!mayCreate(shown)) {
      if (isBroken(shown)) look(); // writes nothing; the next press goes on
      else {
        Object.assign(state, { problem: lookOf(shown) ? "There is nothing to create." : "Look first at what will be created.", done: "" });
        draw();
      }
      return;
    }
    const { repo } = shown;
    const { hash, plan, signature } = lookOf(shown);
    work("send", async (id) => {
      const stop = follow(id);
      try {
        const report = await publishPlan(id, hash, repo, false);
        state.look = { report, plan, hash, signature };
        state.done = "The plan is published.";
      } finally {
        stop();
      }
    });
  }

  // follow reads the session again and again and shows the issues that are there. It
  // returns the function that ends this.
  function follow(id) {
    let timer = null;
    let over = false;
    const next = () => { timer = setTimeout(poll, pollEvery); };
    async function poll() {
      try {
        const { issues } = await readSession(id);
        // Only the issues are taken: the rest can be older than what the page shows by now.
        if (!over && isOpen(id) && JSON.stringify(issues) !== JSON.stringify(shown.issues)) changed({ ...shown, issues });
      } catch { /* the publishing call says what is wrong */ }
      if (!over) next();
    }
    next();
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }

  function stateText(session) {
    const { repo, stage } = session;
    if (!isApproved(session)) return `Approve the plan first. Then you see here what will be created on ${trackerOf(repo)}.`;
    if (!repo) {
      if (unfinishedOf(session)) return "The new repo is not finished yet. When it is, you see here what will be published there.";
      return `Pick the repo first: write its name into the field under “Repo” and press “Read the repo”${canCreate(session) ? ", or create a new repo here" : ""}.`;
    }
    const found = lookOf(session);
    const { done, total } = progressOf(session, found?.report);
    const there = `${done} of ${count(total, "issue is", "issues are")} in ${repo}.`;
    if (found?.report.dry_run) {
      if (!hasWork(found.report) && stage === "published") return `Everything is in ${repo} already. There is nothing to create.`;
      if (isBroken(session)) return `${there} Press “Go on” to create what is still missing in the lists below.`;
      return `The lists below will be created in ${repo}. Nothing is written before you press the last button.`;
    }
    if (stage === "published") return `The plan is published in ${repo}. Each ticket of the plan links to its issue.`;
    if (isBroken(session)) return `Publishing stopped before its end. ${there} Press “Go on” to see what is still missing.`;
    return `The issues will go to ${repo}. Look first at what will be created.`;
  }

  function workingText(session, { working, done }) {
    if (working === "look") return `Ideamill is asking ${trackerOf(session.repo)}. Nothing is written.`;
    if (working === "choose") return `Ideamill is storing your choice and looks again. Nothing is written to ${trackerOf(session.repo)}.`;
    if (working !== "send") return done;
    const { done: n, total } = progressOf(session, lookOf(session)?.report);
    return `Ideamill is publishing: ${n} of ${count(total, "issue is", "issues are")} there. ${n === total ? "Texts and links follow." : "This takes a few seconds for each issue."}`;
  }

  function draw() {
    const session = shown;
    $("publish").hidden = !session.plan;
    if (!session.plan) return;
    const state = stateOf(session.id);
    const able = isApproved(session) && Boolean(session.repo);
    const found = lookOf(session);
    const { working } = state;
    drawView(session, found);
    for (const button of choosing) disable(button, working !== "");
    write("publish-state", stateText(session));
    write("publish-public", found ? readersOf(found.report) : "");
    write("publish-warning", found?.report.warning ?? ""); // it does not stop the publishing
    $("publish-look").hidden = $("publish-send").hidden = !able;
    write("publish-send", isBroken(session) ? "Go on" : `Create the issues on ${trackerOf(session.repo)}`);
    // The buttons stay enabled for the focus; they do nothing while a call runs.
    disable($("publish-look"), working !== "");
    disable($("publish-send"), working !== "" || !(mayCreate(session) || isBroken(session)));
    write("publish-working", workingText(session, state));
    write("publish-problem", state.problem);
  }

  function disable(button, on) {
    if (on) button.setAttribute("aria-disabled", "true");
    else button.removeAttribute("aria-disabled");
  }

  function drawView({ id, issues = {} }, found) {
    const parts = found ? partsOf(found.report, found.plan) : [];
    for (const { items } of parts) for (const item of items) item.issue = issues?.[item.key] ?? null;
    const doubles = found?.report.dry_run ? doublesOf(found.report, found.plan) : [];
    const now = JSON.stringify([id, doubles, parts]);
    if (now === drawn) return; // keeps the focus on a link
    drawn = now;
    const view = $("publish-view");
    const focused = view.contains(document.activeElement) ? document.activeElement.dataset.double : undefined;
    const { section, buttons } = drawDoubles(doubles, choose);
    choosing = buttons;
    view.replaceChildren(...(doubles.length ? [section] : []), ...parts.map(({ title, items }) => {
      const part = make("section");
      const list = make("ul");
      list.append(...items.map(drawItem));
      part.append(make("h4", title), list);
      return part;
    }));
    // The old button is gone, and the focus with it.
    if (focused) (buttons.find((button) => button.dataset.double === focused) ?? $("publish-look")).focus({ preventScroll: true });
  }

  function drawItem({ text, issue }) {
    const item = make("li", text, "said");
    const address = issueAddress(issue);
    if (!address) return item;
    const link = make("a", `issue ${issueName(issue)}`);
    link.setAttribute("href", address);
    link.setAttribute("target", "_blank"); // the page can hold edits that nobody saved
    link.setAttribute("rel", "noopener noreferrer");
    item.append(": ", link);
    return item;
  }

  $("publish-look").addEventListener("click", look);
  $("publish-send").addEventListener("click", send);

  return { show };
}
