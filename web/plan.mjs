// The plan in the page: milestones, epics and tickets with their scores, the order of the
// work, and the approval. The person edits a draft; only the saved plan can be approved.
import { count, drawChanges, drawLeftOut, listFields, make, makeList, nameOf } from "./planchanges.mjs";
import { approvePlan, instructPlan, makePlan, readOpenSpec, readReadiness, readSession, savePlan, takeOver } from "./sessions.mjs";
import { noStep, stoppedHere } from "./step.mjs";

// The changes of a plan. They work on the plan they get and need no page.

// freeKey returns a key for a new ticket. used has the keys that must not come back.
export function freeKey(plan, used = []) {
  const taken = new Set([...keysOf(plan), ...used]);
  let n = plan.tickets.length + 1;
  while (taken.has(`ticket-${n}`)) n++;
  return `ticket-${n}`;
}

const keysOf = (plan) => [...plan.milestones, ...plan.epics, ...plan.tickets].map(({ key }) => key);

// addTicket puts an empty ticket at the end of the plan and returns it. The fields have the
// order of the server, so that equal plans have equal texts.
export function addTicket(plan, epic, used) {
  const ticket = { key: freeKey(plan, used), epic, title: "New ticket", goal: "", build: [], acceptance: [], tests: [], not_in: [], after: [], risk: "", open: [], covers: [] };
  plan.tickets.push(ticket);
  return ticket;
}

const others = (plan, ticket) => plan.tickets.filter((other) => other !== ticket);

// waitingFor returns the other tickets that wait for this one.
export const waitingFor = (plan, ticket) => others(plan, ticket).filter(({ after }) => after.includes(ticket.key));

// takeOut removes the ticket, also from `after` of the others.
export function takeOut(plan, ticket) {
  plan.tickets = others(plan, ticket);
  if (plan.tickets.some(({ key }) => key === ticket.key)) return; // a double: the key still has a ticket
  for (const other of plan.tickets) other.after = other.after.filter((key) => key !== ticket.key);
}

// keyProblem says why the ticket cannot have that key, or returns "".
export function keyProblem(plan, ticket, key, used = []) {
  if (!/^[a-z0-9-]+$/.test(key)) return "Use only small letters, digits and hyphens for the key.";
  const taken = keysOf({ ...plan, tickets: others(plan, ticket) }).includes(key) || used.includes(key);
  return taken ? `Use another key: ${key} is in use already.` : "";
}

// renameTicket changes the key, also in `after` of all tickets.
export function renameTicket(plan, ticket, key) {
  const old = ticket.key;
  const double = others(plan, ticket).some((other) => other.key === old);
  ticket.key = key;
  if (double) return;
  for (const one of plan.tickets) one.after = one.after.map((k) => (k === old ? key : k));
}

export function setWait(ticket, key, on) {
  ticket.after = ticket.after.filter((k) => k !== key);
  if (on) ticket.after.push(key);
}

// linesOf turns a text field into a list. The words stay as they are, blank lines go.
export const linesOf = (text) => text.split("\n").filter((line) => line.trim() !== "");
const textOf = (list) => list.map((item) => item.replace(/\s*\n\s*/g, " ")).join("\n");

export { nameOf };

// A project in Jira is jira:host/KEY. The host can have a port and a path, so ask this before isGitLab. The name
// jira:8080/group/project still belongs to the GitLab server jira:8080.
export const isJira = (repo) => typeof repo === "string" && /^jira:(?!\d{1,5}\/)/.test(repo);

// A repo on GitHub is owner/name. A project on GitLab is host/group/project, with groups inside groups.
export const isGitLab = (repo) => typeof repo === "string" && !isJira(repo) && repo.split("/").length > 2;

// trackerOf names the place where the issues of a repo are.
export function trackerOf(repo) {
  if (isJira(repo)) return "Jira";
  return isGitLab(repo) ? "GitLab" : "GitHub";
}

// Only GitHub has what Ideamill reads for the interview, and only there Proofmill builds.
export const isOnGitHub = (repo) => trackerOf(repo) === "GitHub";

// issueName is how people name an issue: #12, or SHOP-12 in Jira.
export const issueName = ({ repo, number }) => (isJira(repo) ? `${repo.split("/").at(-1)}-${number}` : `#${number}`);

const gitLabHost = /^(localhost|[a-z0-9-]+(\.[a-z0-9-]+)+|[a-z0-9-]+(\.[a-z0-9-]+)*:\d{1,5})$/i;

// issueAddress returns the page of a stored issue, or "" while it has no number.
export function issueAddress(issue) {
  const { repo, number } = issue ?? {};
  if (!Number.isInteger(number) || number <= 0 || typeof repo !== "string") return "";
  if (isJira(repo)) return jiraAddress(repo, number);
  const [host, ...parts] = repo.split("/");
  if (!isGitLab(repo)) return /^[\w-]+\/[\w.-]+$/.test(repo) && !/\/\.{1,2}$/.test(repo) ? `https://github.com/${repo}/issues/${number}` : "";
  if (!gitLabHost.test(host) || !parts.every(isPart)) return "";
  return `${schemeOf(host)}://${repo}/-/issues/${number}`;
}

const isPart = (part) => /^[\w.][\w.-]*$/.test(part) && !/^\.{1,2}$/.test(part);

// The server accepts plain http only for this machine.
const schemeOf = (host) => (/^(localhost|127(\.\d+){3})(:\d+)?$/i.test(host) ? "http" : "https");

function jiraAddress(repo, number) {
  const [host, ...path] = repo.slice("jira:".length).split("/");
  const key = path.pop() ?? "";
  if (!gitLabHost.test(host) || !path.every(isPart) || !/^[A-Z][A-Z0-9_]+$/.test(key)) return "";
  return `${schemeOf(host)}://${[host, ...path].join("/")}/browse/${key}-${number}`;
}

export function takeOutQuestion(plan, ticket, hasIssue, place = "GitHub") {
  const waiting = waitingFor(plan, ticket);
  const parts = [`Take the ticket ${nameOf(ticket)} out of the plan?`];
  if (waiting.length) parts.push(`${count(waiting.length, "ticket waits", "tickets wait")} for it and will not wait any more: ${waiting.map(nameOf).join(", ")}.`);
  if (hasIssue) parts.push(`Its issue on ${place} stays.`);
  return parts.join("\n");
}

// waitsText says in words what a ticket waits for.
export function waitsText(plan, ticket) {
  if (!ticket.after.length) return "Waits for nothing.";
  const names = ticket.after.map((key) => {
    const other = plan.tickets.find((one) => one.key === key);
    return other ? nameOf(other) : `${key || "an empty key"}, which is not in the plan`;
  });
  return `Waits for: ${names.join("; ")}.`;
}

// wavesOf returns the order of the work in words. waves are the keys that the server sent.
export function wavesOf(plan, waves) {
  return waves.map((keys, i) => ({
    title: `Wave ${i + 1} of ${waves.length}: ${i === 0 ? "start with these" : `when wave ${i} is finished`}`,
    items: keys.map((key) => plan.tickets.find((ticket) => ticket.key === key)).map((ticket) => `${nameOf(ticket)}. ${waitsText(plan, ticket)}`),
  }));
}

const outdated = "The plan changed meanwhile, so the proposed changes do not fit any more. Ask for them again.";

const $ = (id) => document.getElementById(id);

// saveFile gives the blob to the browser as a download.
function saveFile(blob, name) {
  const link = make("a");
  const address = URL.createObjectURL(blob);
  link.setAttribute("href", address);
  link.setAttribute("download", name);
  link.click();
  setTimeout(() => URL.revokeObjectURL(address), 10_000); // the browser reads it after the click
}

// startPlan connects the controls. changed gets each session that a call returns while that
// session is open. step is the line of step.mjs, and made gets the session after a new plan was made. The result's show draws
// a session, or puts it away for null, and unsaved tells whether the plan of a session has edits that nobody saved.
export function startPlan(changed, step = noStep, made = () => {}) {
  const states = new Map(); // id of a session -> what the page knows of its plan
  let shown = null;
  let drawnFor = null; // the state that stands in the page
  let controls = new Map(); // name -> control, to find the focus again after drawing
  let drawnChanges = null; // the proposal in the page: {proposal, mark}
  let live = []; // functions that write texts again after a field changed
  const numbers = new WeakMap(); // epic or ticket of a draft -> a number that no edit changes
  let last = 0;

  function numberOf(thing) {
    if (!numbers.has(thing)) numbers.set(thing, ++last);
    return numbers.get(thing);
  }

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        report: null, // the newest answer about the plan: plan, plan_sha256, spec_sha256, approved, problems, scores, waves
        draft: null, // the plan in the page, with the edits
        base: "", // text of the saved plan that the draft started from
        seen: "", // what the session said when the report was asked for
        turn: 0, // counts the questions, so that a slow old answer does not win
        loading: null, // the promise of the question that runs
        conflict: false, // the saved plan is another one than base
        working: "", problem: "", done: "",
        asksModel: false, // what works holds the session in the server, and the line of step.mjs shows it
        keyProblem: "", // why a typed key was not taken; saving does not hide it
        instruction: "", // what stands in the field while another session is open
        proposal: null, // {hash, instruction, changes, leftOut, chosen} until each change is decided
        said: "", // news about the proposal
        open: new Set(), editing: new Set(), // epics and tickets of the draft
      });
    }
    return states.get(id);
  }

  const isDirty = (state) => state.draft !== null && JSON.stringify(state.draft) !== state.base;
  const isOpen = (id) => shown?.id === id;
  const issueKeys = () => Object.keys(shown.issues ?? {});
  const scope = () => (shown.brief?.in_scope ?? []).filter((item) => item.trim() !== "");
  // Whatever changes the report. Without a change nothing is asked.
  const signature = (session) => JSON.stringify([session.plan, session.stage, session.approvals, session.brief?.in_scope, session.specs]);

  function show(session) {
    shown = session;
    if (!session) return;
    const state = stateOf(session.id);
    if (session.plan && state.seen !== signature(session)) load(session);
    if (drawnFor !== state) {
      if (drawnFor) drawnFor.instruction = $("instruct").value;
      $("instruct").value = state.instruction;
      draw();
    } else {
      for (const write of live) write(); // issues get their numbers while the plan stays the same
      drawState();
    }
  }

  function load(session) {
    const state = stateOf(session.id);
    const turn = ++state.turn;
    state.seen = signature(session);
    state.loading = (async () => {
      try {
        const report = await readReadiness(session.id);
        if (turn !== state.turn) return;
        take(state, report);
      } catch (error) {
        if (turn !== state.turn) return;
        state.seen = ""; // ask again at the next chance
        state.problem = error.message;
      }
      state.loading = null;
      if (isOpen(session.id)) draw();
    })();
    return state.loading;
  }

  // take puts a report into the state. Edits that nobody saved stay.
  function take(state, report) {
    if (state.proposal && state.proposal.hash !== report.plan_sha256) Object.assign(state, { proposal: null, said: state.proposal.changes.length ? outdated : "" });
    const text = JSON.stringify(report.plan);
    if (isDirty(state) && text !== state.base && text !== JSON.stringify(state.draft)) {
      state.conflict = true;
      return;
    }
    if (!isDirty(state) && text !== state.base) {
      const { open, draft } = state;
      state.draft = JSON.parse(text);
      // What was unfolded stays so, as far as the keys are the same.
      const keys = (things) => things.filter((thing) => open.has(thing)).map(({ key }) => key);
      const epics = keys(draft?.epics ?? []);
      const tickets = keys(draft?.tickets ?? []);
      state.open = new Set([...state.draft.epics.filter(({ key }) => epics.includes(key)), ...state.draft.tickets.filter(({ key }) => tickets.includes(key))]);
      state.editing = new Set();
    }
    const texts = report.plan.tickets.map((ticket) => JSON.stringify(ticket)); // to find the score of a ticket
    Object.assign(state, { report: { ...report, texts }, base: text, conflict: false });
  }

  // work runs one call at a time. The person may open another session meanwhile. name is the one of step.mjs for a call that
  // the server refuses while another step runs, and stop ends it. It returns the session of the call, or null after an error.
  async function work(words, done, call, name = "", stop = undefined) {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working || (name && step.busy(id))) return null;
    Object.assign(state, { working: words, asksModel: name !== "", problem: "", done: "" });
    const ended = name ? step.begin(id, name, stop) : () => {};
    let failure = null;
    let session = null;
    drawState();
    try {
      session = await call(id, state);
      if (session) {
        state.done = done;
        await arrived(id, session);
      }
    } catch (error) {
      failure = error;
      state.problem = error.message;
      // Something changed meanwhile: get it, so that the person can look at it.
      if (error.status === 409) await readSession(id).then((newer) => arrived(id, newer)).catch(() => { state.seen = ""; });
    }
    state.working = "";
    ended(failure);
    if (isOpen(id)) drawState();
    return failure ? null : session;
  }

  async function arrived(id, session) {
    if (isOpen(id)) changed(session); // calls show, which loads what is new
    await stateOf(id).loading;
  }

  async function askForPlan() {
    const state = stateOf(shown.id);
    if (state.working || step.busy(shown.id)) return;
    const loss = isDirty(state) ? " and the changes that you did not save" : "";
    if (shown.plan && !window.confirm(`Make a new plan from the brief? It replaces the present plan${loss}.`)) return;
    const before = JSON.stringify(state.draft);
    const session = await work("Ideamill is making the plan. This can take many minutes.", "The plan is made.", async (id) => {
      const session = await makePlan(id);
      if (JSON.stringify(state.draft) === before) state.base = before; // the person gave these edits up
      return session;
    }, "plan");
    if (session) made(session);
  }

  function save() {
    const current = stateOf(shown.id);
    if (!current.report || current.working) return;
    if (!isDirty(current)) {
      Object.assign(current, { problem: "", done: "There is nothing to save." });
      drawState();
      return;
    }
    work("Ideamill is saving the plan.", "The plan is saved.", async (id, state) => {
      await state.loading;
      // After a failed question the hash can be an old one.
      if (!state.seen && isOpen(id)) await load(shown);
      if (!state.seen) throw new Error(state.problem);
      if (state.conflict) return null; // the page says what to do
      const sent = JSON.stringify(state.draft);
      const session = await savePlan(id, state.draft, state.report.plan_sha256);
      state.base = sent;
      state.seen = "";
      return session;
    });
  }

  // approve sends the hash of the plan in the page and the one of its requirements, and only if it is the saved one.
  function approve() {
    const state = stateOf(shown.id);
    if (!state.report || state.working) return;
    const problem = isDirty(state) ? "Save your changes first, then approve the plan." : state.report.problems.length ? "Correct the errors of the plan first, then approve it." : "";
    if (problem) {
      Object.assign(state, { problem, done: "" });
      drawState();
      return;
    }
    work("Ideamill is storing the approval.", "", (id) => approvePlan(id, state.report.plan_sha256, state.report.spec_sha256));
  }

  // download gets the files of the saved plan, so the edits have to be saved first.
  function download() {
    const state = stateOf(shown.id);
    if (!state.report || state.working) return;
    if (isDirty(state)) {
      Object.assign(state, { problem: "Save your changes first, then download the files.", done: "" });
      drawState();
      return;
    }
    work("Ideamill is making the files.", "", async (id) => {
      saveFile(await readOpenSpec(id), `ideamill-${id}.zip`);
      state.done = "The OpenSpec files are downloaded. Unpack them in the folder of your repo.";
    });
  }

  // instruct asks what the words in the field would change. The plan stays as it is.
  function instruct() {
    const state = stateOf(shown.id);
    if (!state.report || state.working || step.busy(shown.id)) return;
    const instruction = $("instruct").value.trim();
    const problem = instruction === "" ? "Say or type first what should be different." : isDirty(state) ? "Save your changes or drop them first, then say what should be different." : "";
    if (problem) {
      Object.assign(state, { problem, done: "" });
      drawState();
      return;
    }
    state.said = "";
    const giveUp = new AbortController(); // the work in the server ends with its request
    work("Ideamill is looking for what has to change. This can take minutes.", "", async (id) => {
      const { plan_sha256: hash, changes, left_out: leftOut = [] } = await instructPlan(id, instruction, giveUp.signal).catch((error) => {
        throw giveUp.signal.aborted ? new Error(stoppedHere, { cause: error }) : error;
      });
      // The page can show an older plan than the one that the model saw.
      if (hash !== state.report?.plan_sha256) await arrived(id, await readSession(id));
      if (isOpen(id) && hash !== state.report?.plan_sha256) Object.assign(state, { proposal: null, said: outdated });
      else if (!changes.length && !leftOut.length) Object.assign(state, { proposal: null, said: "Nothing would change. Say it in other words, or name the ticket." });
      else {
        state.proposal = { hash, instruction, changes, leftOut, chosen: new Map() };
        if (changes.length) state.said = `${count(changes.length, "change is", "changes are")} proposed. Decide about each one. The plan stays as it is until you have decided about all of them.`;
      }
      return null;
    }, "changes", () => giveUp.abort());
  }

  // choose keeps a decision. The last one sends all changes that were taken over in one call.
  function choose(i, taken) {
    const state = stateOf(shown.id);
    const { proposal } = state;
    if (!proposal || state.working || step.busy(shown.id)) return;
    const { changes, chosen } = proposal;
    chosen.set(i, taken);
    Object.assign(state, { problem: "", done: "", said: "" });
    const open = changes.length - chosen.size;
    const wanted = changes.filter((_, n) => chosen.get(n));
    if (open) state.said = `${count(open, "change is", "changes are")} still to be decided.`;
    else if (!wanted.length) Object.assign(state, { proposal: null, said: "You left everything as it was." });
    else if (isDirty(state)) state.problem = "Drop the changes that you did not save, then choose again. If you save them, ask for the proposed changes again.";
    else {
      work("Ideamill is changing the plan.", `${count(wanted.length, "change is", "changes are")} taken over.`, async (id) => {
        const session = await takeOver(id, proposal.hash, wanted);
        state.proposal = null;
        if (drawnFor !== state) state.instruction = "";
        else if ($("instruct").value.trim() === proposal.instruction) $("instruct").value = "";
        return session;
      }, "changes", null);
      return;
    }
    drawState();
  }

  // drawProposal builds the changes only when they are others, so that the focus stays.
  function drawProposal(state) {
    const fits = state.proposal && state.report && state.proposal.hash === state.report.plan_sha256;
    const proposal = fits ? state.proposal : null;
    if (drawnChanges?.proposal !== proposal) {
      const box = $("changes");
      const inside = box.contains(document.activeElement);
      const keys = { issues: issueKeys(), hand: Object.keys(shown.hand_edited ?? {}) };
      const { nodes, mark } = proposal ? drawChanges(state.report.plan, proposal.changes, keys, proposal.chosen, choose) : { nodes: [], mark() {} };
      drawnChanges = { proposal, mark };
      box.replaceChildren(...drawLeftOut(proposal?.leftOut ?? []), ...nodes);
      box.hidden = !proposal;
      if (inside) $("plan-title").focus(); // the button is gone
    }
    drawnChanges.mark(state.working !== "" || step.busy(shown.id));
    write("instruct-state", state.said);
  }

  function drop() {
    const state = stateOf(shown.id);
    if (state.working || !window.confirm("Drop all changes that you did not save?")) return;
    Object.assign(state, { report: null, draft: null, base: "", conflict: false, problem: "", keyProblem: "", done: "Your changes are dropped." });
    $("plan-title").focus(); // the button goes away
    load(shown);
  }

  // edited follows a change that keeps all controls in their places.
  function edited() {
    for (const write of live) write();
    const state = stateOf(shown.id);
    Object.assign(state, { problem: "", keyProblem: "", done: "" });
    drawState();
  }

  // rebuilt follows a change that moves controls. focus names the one to go to.
  function rebuilt(focus) {
    Object.assign(stateOf(shown.id), { problem: "", keyProblem: "", done: "" });
    draw(focus);
  }

  function write(id, text) {
    if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
  }

  function drawState() {
    const state = stateOf(shown.id);
    const { report, working, problem, keyProblem, done, conflict } = state;
    const dirty = isDirty(state);
    $("plan-none").hidden = Boolean(shown.plan);
    $("plan-make").textContent = shown.plan ? "Make a new plan from the brief" : "Make the plan from the brief";
    $("plan-view").hidden = $("plan-buttons").hidden = $("instruct-box").hidden = !report;
    $("plan-drop").hidden = !dirty;
    $("plan-drop").textContent = conflict ? "Drop my changes and show the new plan" : "Drop my changes";
    $("plan-load").hidden = !shown.plan || Boolean(state.loading) || state.seen !== "" || working !== "";
    $("plan-working").hidden = working !== "" && state.asksModel && step.shows;
    write("plan-working", working || (state.loading && !report ? "Ideamill is reading the plan." : done));
    write("plan-problem", [problem, keyProblem].filter(Boolean).join(" "));
    write("plan-state", report ? stateText(state, dirty) : "");
    for (const id of ["plan-make", "plan-save", "plan-approve", "plan-openspec", "plan-drop", "instruct-send"]) {
      if (working || (["plan-make", "instruct-send"].includes(id) && step.busy(shown.id))) $(id).setAttribute("aria-disabled", "true"); // stays enabled for the focus
      else $(id).removeAttribute("aria-disabled");
    }
    drawProposal(state);
  }

  function stateText({ report, conflict }, dirty) {
    if (conflict) return "The plan was changed elsewhere, and your changes are not saved. Copy what you want to keep, then drop your changes to see the new plan.";
    const back = Object.keys(shown.approvals ?? {}).length > 0;
    if (dirty) return `Your changes are not saved. Save them first, then approve the plan.${report.approved ? " Saving a change takes the approval back." : ""}`;
    if (report.approved) return shown.stage === "published" ? "This plan is approved and published." : "This plan is approved. A change takes the approval back.";
    const n = report.problems.length;
    const now = n ? `${count(n, "error has", "errors have")} to be corrected before you can approve it.` : "You can approve it.";
    return back ? `The plan${report.spec_sha256 ? " or its requirements" : ""} changed after the approval, so the approval is taken back. ${now}` : `This plan is not approved yet. ${now}`;
  }

  // draw builds the whole view again and brings the focus back.
  function draw(focus) {
    const state = stateOf(shown.id);
    const inside = $("plan-view").contains(document.activeElement);
    const old = inside ? document.activeElement : null;
    const name = focus ?? [...controls].find(([, control]) => control === old)?.[0];
    controls = new Map();
    live = [];
    drawnFor = state;
    $("plan-view").replaceChildren(...(state.report ? drawPlan(state) : []));
    drawState();
    if (!focus && !inside) return;
    const next = controls.get(name);
    (next ?? $("plan-title")).focus({ preventScroll: next !== undefined && !focus });
    if (next && old && !focus && typeof old.selectionStart === "number") next.setSelectionRange?.(old.selectionStart, old.selectionEnd);
  }

  function control(name, element) {
    controls.set(name, element);
    return element;
  }

  // following gives the element a text that is written again after each edit.
  function following(element, text) {
    const put = () => {
      const now = text();
      if (element.textContent !== now) element.textContent = now;
    };
    put();
    live.push(put);
    return element;
  }

  function button(name, text, label, action) {
    const element = control(name, make("button", text));
    element.setAttribute("type", "button");
    const put = () => element.setAttribute("aria-label", `${text}: ${label()}`);
    put();
    live.push(put);
    element.addEventListener("click", action);
    return element;
  }

  function folding(state, thing, name, text) {
    const details = make("details");
    const summary = following(control(name, make("summary")), text);
    // The space bar unfolds here; voice.mjs would start a recording with it.
    summary.addEventListener("keydown", (event) => {
      if (event.key === " ") event.stopPropagation();
    });
    details.open = state.open.has(thing);
    details.addEventListener("toggle", () => {
      if (details.open) state.open.add(thing);
      else state.open.delete(thing);
    });
    details.append(summary);
    return details;
  }

  function drawPlan(state) {
    const { draft, report } = state;
    const parts = [];
    if (draft.summary) parts.push(make("p", draft.summary, "said"));
    if (report.problems.length) {
      parts.push(make("h4", "Errors to correct"), makeList("ul", report.problems.map(({ key, text }) => (key ? `${key}: ${text}` : text))));
    }
    parts.push(make("h4", "Steps"));
    const steps = make("ol", "", "steps");
    // A broken plan can use a key twice or name one that does not exist. Everything is shown once.
    const rest = { epics: [...draft.epics], tickets: [...draft.tickets] };
    const pick = (kind, fits) => {
      const found = rest[kind].filter(fits);
      rest[kind] = rest[kind].filter((one) => !fits(one));
      return found;
    };
    const epicsOf = (fits) => pick("epics", fits).map((epic) => drawEpic(state, epic, pick("tickets", (t) => t.epic === epic.key)));
    draft.milestones.forEach((milestone, i) => {
      const step = make("li");
      step.append(make("h5", `Step ${i + 1}: ${milestone.title || milestone.key}`), make("p", milestone.goal, "said"), ...epicsOf((e) => e.milestone === milestone.key));
      steps.append(step);
    });
    parts.push(steps);
    const lost = epicsOf(() => true);
    if (lost.length) parts.push(make("h4", "Epics without a step"), ...lost);
    if (rest.tickets.length) parts.push(make("h4", "Tickets without an epic"), drawTickets(state, rest.tickets));

    parts.push(make("h4", "Order of the work"));
    parts.push(following(make("p", "", "empty"), () => (isDirty(state) ? "This is the order of the saved plan. Save your changes to see the new one." : "")));
    const waves = wavesOf(report.plan, report.waves);
    if (!waves.length) parts.push(make("p", report.plan.tickets.length ? "There is no order yet: correct the errors first." : "There are no tickets yet.", "empty"));
    for (const { title, items } of waves) parts.push(make("h5", title), makeList("ol", items));
    return parts;
  }

  function drawEpic(state, epic, tickets) {
    const n = numberOf(epic);
    const details = folding(state, epic, `epic-${n}`, () => `Epic: ${epic.title || epic.key} – ${count(tickets.length, "ticket", "tickets")}`);
    if (epic.goal) details.append(make("p", epic.goal, "said"));
    details.append(drawTickets(state, tickets), button(`add-${n}`, "Add a ticket", () => epic.title || epic.key, () => {
      const ticket = addTicket(state.draft, epic.key, issueKeys());
      state.open.add(ticket);
      state.editing.add(ticket);
      rebuilt(`title-${numberOf(ticket)}`);
    }));
    return details;
  }

  function drawTickets(state, tickets) {
    const list = make("ul", "", "tickets");
    list.append(...tickets.map((ticket) => {
      const item = make("li");
      item.append(drawTicket(state, ticket), drawIssue(ticket));
      return item;
    }));
    return list;
  }

  // drawIssue makes the link to the issue of a ticket. It is hidden until there is one.
  function drawIssue(ticket) {
    const line = make("p");
    const link = control(`issue-${numberOf(ticket)}`, make("a"));
    link.setAttribute("target", "_blank"); // the page can hold edits that nobody saved
    link.setAttribute("rel", "noopener noreferrer");
    const put = () => {
      const issue = shown.issues?.[ticket.key];
      const address = issueAddress(issue);
      line.hidden = !address;
      if (!address || link.getAttribute("href") === address) return;
      link.setAttribute("href", address);
      link.textContent = `Issue ${issueName(issue)} on ${trackerOf(issue.repo)}`;
    };
    put();
    live.push(put);
    line.append(link);
    return line;
  }

  // scoreOf returns the score of exactly this text of the ticket, or nothing after an edit.
  function scoreOf({ report }, ticket) {
    return report.scores[report.texts.indexOf(JSON.stringify(ticket))];
  }

  function drawTicket(state, ticket) {
    const n = numberOf(ticket);
    const editing = state.editing.has(ticket);
    const details = folding(state, ticket, `ticket-${n}`, () => {
      const score = scoreOf(state, ticket);
      return `${nameOf(ticket)} – ${score ? `score ${score.score} of 100, ${score.result}` : "changed, the score comes with saving"}`;
    });
    const score = scoreOf(state, ticket);
    if (score?.problems.length) {
      const missing = make("div");
      missing.append(make("h6", "What is missing"), makeList("ul", score.problems.map(({ lost, text }) => `${text} (${count(lost, "point", "points")} lost)`)));
      live.push(() => { missing.hidden = !scoreOf(state, ticket); });
      details.append(missing);
    }
    details.append(editing ? drawFields(state, ticket, n) : drawText(state, ticket));
    const buttons = make("div", "", "buttons");
    buttons.append(
      button(`edit-${n}`, editing ? "Finish editing" : "Edit", () => nameOf(ticket), () => {
        if (editing) state.editing.delete(ticket);
        else state.editing.add(ticket);
        draw(editing ? `edit-${n}` : `title-${n}`);
      }),
      button(`out-${n}`, "Take out", () => nameOf(ticket), () => {
        if (!window.confirm(takeOutQuestion(state.draft, ticket, issueKeys().includes(ticket.key), trackerOf(shown.issues?.[ticket.key]?.repo)))) return;
        takeOut(state.draft, ticket);
        const epic = state.draft.epics.find(({ key }) => key === ticket.epic);
        rebuilt(epic ? `epic-${numberOf(epic)}` : "");
      }),
    );
    details.append(buttons);
    return details;
  }

  function drawText(state, ticket) {
    const box = make("div");
    const part = (title, items) => {
      if (items.length) box.append(make("h6", title), makeList("ul", items));
    };
    box.append(make("p", ticket.goal || "No goal yet.", ticket.goal ? "said" : "empty"));
    for (const [field, title] of listFields) part(title, ticket[field]);
    part("Covers of the scope", ticket.covers);
    box.append(make("p", `Risk: ${ticket.risk || "not chosen"}`), following(make("p", "", "said"), () => waitsText(state.draft, ticket)));
    return box;
  }

  function drawFields(state, ticket, n) {
    const { draft } = state;
    const box = make("div", "", "fields");
    box.setAttribute("role", "group");
    box.setAttribute("aria-label", `Fields of ${nameOf(ticket)}`);
    const field = (name, title, element, value) => {
      const label = make("label", title);
      control(`${name}-${n}`, element);
      label.append(element);
      element.value = value;
      box.append(label);
      return element;
    };
    const typed = (name, title, tag, value, set) => {
      const element = field(name, title, make(tag), value);
      if (tag === "input") element.setAttribute("type", "text");
      else element.setAttribute("rows", "3");
      element.addEventListener("input", () => {
        set(element.value);
        edited();
      });
    };
    const chosen = (name, title, options, value, set) => {
      const element = make("select");
      for (const [key, text] of options) {
        const option = make("option", text);
        option.value = key;
        element.append(option);
      }
      field(name, title, element, value).addEventListener("change", () => set(element.value));
    };

    const fixed = issueKeys().includes(ticket.key);
    const key = field("key", fixed ? "Key (fixed, because the ticket has an issue already)" : "Key", make("input"), ticket.key);
    for (const [name, value] of [["type", "text"], ["autocomplete", "off"], ["autocapitalize", "none"], ["spellcheck", "false"]]) key.setAttribute(name, value);
    if (fixed) key.setAttribute("readonly", "");
    // Only a finished key counts, because it also changes the tickets that wait for this one.
    else key.addEventListener("change", () => {
      const next = key.value.trim();
      const problem = next === ticket.key ? "" : keyProblem(draft, ticket, next, issueKeys());
      if (!problem) renameTicket(draft, ticket, next);
      key.value = ticket.key;
      edited();
      if (!problem) return;
      state.keyProblem = `${problem} The ticket keeps the key ${ticket.key || "it had"}.`;
      drawState();
    });
    typed("title", "Title", "input", ticket.title, (text) => { ticket.title = text; });
    chosen("epic", "Epic", choices(draft.epics.map((e) => [e.key, e.title || e.key]), ticket.epic), ticket.epic, (epic) => {
      ticket.epic = epic;
      const target = draft.epics.find((e) => e.key === epic);
      if (target) state.open.add(target); // or the ticket would be out of sight
      rebuilt(`epic-${n}`);
    });
    typed("goal", "Goal: what works afterwards", "textarea", ticket.goal, (text) => { ticket.goal = text; });
    for (const [name, title] of listFields) {
      typed(name, `${title}, one on each line`, "textarea", textOf(ticket[name]), (text) => { ticket[name] = linesOf(text); });
    }
    chosen("risk", "Risk", choices([["low", "low"], ["medium", "medium"], ["high", "high"]], ticket.risk), ticket.risk, (risk) => {
      ticket.risk = risk;
      edited();
    });

    const waits = others(draft, ticket).map((other) => ({ key: () => other.key, text: () => nameOf(other) }));
    const strange = ticket.after.filter((k) => !others(draft, ticket).some((other) => other.key === k));
    waits.push(...[...new Set(strange)].map((k) => ({ key: () => k, text: () => (k === ticket.key ? "itself" : `${k || "an empty key"} (not in the plan)`) })));
    box.append(drawChecks(`after-${n}`, "Waits for", waits, (k) => ticket.after.includes(k), (k, on) => setWait(ticket, k, on)));
    const items = [...new Set([...scope(), ...ticket.covers])];
    const covers = items.map((item) => ({ key: () => item, text: () => (scope().includes(item) ? item : `${item} (not in the scope)`) }));
    box.append(drawChecks(`covers-${n}`, "Covers of the scope", covers, (item) => ticket.covers.includes(item), (item, on) => {
      ticket.covers = ticket.covers.filter((one) => one !== item);
      if (on) ticket.covers.push(item);
    }));
    return box;
  }

  // choices adds the present value to the options if it is none of them.
  function choices(options, value) {
    return options.some(([key]) => key === value) ? options : [[value, value ? `${value} (unknown)` : "not chosen"], ...options];
  }

  function drawChecks(name, title, options, isOn, set) {
    const group = make("fieldset");
    group.append(make("legend", title));
    if (!options.length) group.append(make("p", "There is nothing to choose.", "empty"));
    options.forEach(({ key, text }, i) => {
      const label = make("label", "", "choice");
      const box = control(`${name}-${i}`, make("input"));
      box.setAttribute("type", "checkbox");
      box.checked = isOn(key());
      box.addEventListener("change", () => {
        set(key(), box.checked);
        edited();
      });
      label.append(box, following(make("span"), text));
      group.append(label);
    });
    return group;
  }

  step.listen((id) => { if (isOpen(id)) drawState(); });
  $("plan-make").addEventListener("click", askForPlan);
  $("plan-save").addEventListener("click", save);
  $("plan-approve").addEventListener("click", approve);
  $("plan-openspec").addEventListener("click", download);
  $("plan-drop").addEventListener("click", drop);
  $("instruct-send").addEventListener("click", instruct);
  $("plan-load").addEventListener("click", () => {
    $("plan-title").focus(); // the button goes away
    stateOf(shown.id).problem = "";
    load(shown);
    drawState();
  });

  return { show, unsaved: (id) => isDirty(stateOf(id)) };
}
