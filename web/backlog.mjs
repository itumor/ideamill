// The backlog: the proposals of all sessions on one page. A person accepts, rejects or puts off each of them. The
// server is only asked when the page is opened.
import { decideProposal, lookForProposals, readBacklog, sessionHash } from "./sessions.mjs";
import { startWatch } from "./watch.mjs";

const sizes = ["small", "medium", "large"];
const sizeNames = { small: "Small: one ticket", medium: "Medium: a few tickets", large: "Large: a new plan" };
const kindNames = { repair: "Repair", finish: "Finish", improve: "Improve", new: "New" };
const stateNames = { proposed: "Not decided", later: "Put off", rejected: "Rejected", accepted: "Accepted" };
const nothing = {
  proposed: "No proposal waits for a decision.", later: "Nothing was put off.", rejected: "Nothing was rejected.",
  accepted: "Nothing was accepted.", all: "There are no proposals yet.",
};

// Choices of the filter by repo. The name of a repo has a slash, so none looks like these.
export const everyRepo = "all";
export const noRepo = "none";

// sorted returns the proposals, given the oldest first, in the order "use" or "size". The use is a text, so its order
// is that of the model, which names the most useful first; a newer look comes before an older one.
export function sorted(proposals, by) {
  const byUse = proposals.map((proposal, at) => ({ proposal, at }))
    .sort((a, b) => b.proposal.look - a.proposal.look || a.at - b.at)
    .map(({ proposal }) => proposal);
  if (by !== "size") return byUse;
  return byUse.sort((a, b) => sizes.indexOf(a.size) - sizes.indexOf(b.size)); // equal ones stay in the order of use
}

// filtered returns the proposals of one repo in one state; state can be "all".
export const filtered = (proposals, repo, state) => proposals.filter((one) =>
  (repo === everyRepo || (one.repo || noRepo) === repo) && (state === "all" || one.state === state));

// reposOf returns the choices of the filter as [value, name].
export function reposOf(proposals) {
  const names = [...new Set(proposals.map(({ repo }) => repo).filter(Boolean))].sort();
  const without = proposals.some(({ repo }) => !repo) ? [[noRepo, "Without a repo"]] : [];
  return [[everyRepo, "All repos"], ...names.map((name) => [name, name]), ...without];
}

const $ = (id) => document.getElementById(id);

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

// startBacklog connects the controls. started gets the id of the session that accepting a proposal has opened. The
// result's open reads the backlog and shows it.
export function startBacklog(started) {
  let proposals = null; // null until they were read
  let reading = 0; // counts what changes the list, so that a slow old answer does not win
  let looking = false;
  let deciding = false;
  let rejecting = null; // {id, text}: the form for the reason is open
  let repos = ""; // what stands in the filter
  let controls = new Map(); // id of a proposal and name of a control -> the control, to keep the focus

  function say(problem, news = "") {
    $("backlog-problem").textContent = problem;
    $("backlog-working").textContent = news || (looking ? "Ideamill is looking for proposals. This can take a few minutes." : "");
  }

  async function open() {
    const turn = ++reading;
    say("");
    try {
      const answer = await readBacklog();
      if (turn !== reading) return;
      proposals = answer.proposals;
      draw();
    } catch (error) {
      if (turn === reading) say(error.message);
    }
  }

  async function look() {
    if (looking) return;
    looking = true;
    $("backlog-look").setAttribute("aria-disabled", "true");
    say("");
    const known = proposals && new Set(proposals.map(({ id }) => id));
    let problem = "";
    let news = "";
    try {
      await lookForProposals();
      // What was decided meanwhile can be newer than this answer, so the list is read again.
      const turn = ++reading;
      const answer = await readBacklog();
      const count = known ? answer.proposals.filter(({ id }) => !known.has(id)).length : -1;
      news = count < 0 ? "Ideamill has looked for proposals." : count === 0 ? "There is nothing new to propose." : count === 1 ? "1 new proposal." : `${count} new proposals.`;
      if (turn === reading) {
        proposals = answer.proposals;
        draw();
      }
    } catch (error) {
      problem = error.message;
    }
    looking = false;
    $("backlog-look").removeAttribute("aria-disabled");
    say(problem, news);
  }

  // decide sends one decision at a time, so a double click sends one.
  async function decide(id, decision, done, more) {
    if (deciding) return;
    deciding = true;
    markBusy();
    say("");
    let decided = null;
    let failure = null;
    try {
      decided = await decideProposal(id, decision, more);
    } catch (error) {
      failure = error;
    }
    deciding = false;
    if (failure) {
      markBusy();
      if (failure.status === 409) await open(); // it was decided in another window
      say(failure.message);
      return;
    }
    reading++; // an answer that is on its way does not know this decision
    proposals = proposals.map((one) => (one.id === id ? decided : one));
    if (rejecting?.id === id) rejecting = null;
    draw();
    say("", done);
    if (decision !== "accept") return;
    try {
      await started(decided.started);
    } catch (error) {
      say(error.message);
    }
  }

  // markBusy keeps the buttons enabled for the focus; decide does nothing while a call runs.
  function markBusy() {
    for (const [, control] of controls) {
      if (control.tagName.toLowerCase() !== "button") continue;
      if (deciding) control.setAttribute("aria-disabled", "true");
      else control.removeAttribute("aria-disabled");
    }
  }

  function draw() {
    if (!proposals) return;
    drawRepos();
    const state = $("backlog-state").value || "proposed";
    const shown = sorted(filtered(proposals, $("backlog-repo").value, state), $("backlog-sort").value);
    const focused = [...controls].find(([, control]) => control === document.activeElement)?.[0];
    controls = new Map();
    $("backlog-list").replaceChildren(...shown.map(drawProposal));
    $("backlog-none").hidden = shown.length > 0;
    $("backlog-none").textContent = $("backlog-repo").value === everyRepo ? nothing[state] : "This repo has no such proposal.";
    markBusy();
    // The old control is gone, and the focus with it.
    if (focused) (controls.get(focused) ?? $("backlog-title")).focus({ preventScroll: true });
  }

  function drawRepos() {
    const choices = reposOf(proposals);
    const text = JSON.stringify(choices);
    if (text === repos) return;
    repos = text;
    const chosen = $("backlog-repo").value;
    $("backlog-repo").replaceChildren(...choices.map(([value, name]) => {
      const option = make("option", name);
      option.setAttribute("value", value);
      return option;
    }));
    $("backlog-repo").value = choices.some(([value]) => value === chosen) ? chosen : everyRepo;
  }

  function drawProposal(one) {
    const item = make("li");
    const about = [kindNames[one.kind] ?? one.kind, sizeNames[one.size] ?? one.size, one.repo || "Without a repo", stateNames[one.state] ?? one.state];
    const sources = make("ul");
    sources.append(...one.sources.map(({ id, text }) => make("li", text ? `${id}: ${text}` : id, "said")));
    item.append(
      make("h3", one.title), make("p", about.join(" · "), "who"),
      make("p", `Use: ${one.use}`, "said"), make("p", `Why: ${one.reason}`, "said"),
      make("p", "It rests on", "who"), sources,
    );
    if (one.why) item.append(make("p", `Rejected because: ${one.why}`, "said"));
    const from = make("a", `From the session: ${one.session_title || one.session}`);
    from.href = sessionHash(one.session);
    item.append(from);
    if (rejecting?.id === one.id && one.state !== "accepted" && one.state !== "rejected") item.append(drawReason(one));
    else item.append(drawButtons(one));
    return item;
  }

  function button(one, name, text, action) {
    const element = make("button", text);
    element.setAttribute("type", action ? "button" : "submit");
    element.setAttribute("aria-label", `${text}: ${one.title}`);
    if (action) element.addEventListener("click", action);
    controls.set(`${one.id}/${name}`, element);
    return element;
  }

  function drawButtons(one) {
    const buttons = make("div", "", "buttons");
    if (one.state === "accepted") {
      if (one.started) {
        const link = make("a", "Open its session");
        link.href = sessionHash(one.started);
        buttons.append(link);
      }
      return buttons;
    }
    if (one.state !== "rejected") {
      buttons.append(
        button(one, "accept", "Accept", () => decide(one.id, "accept", "The proposal is accepted.")),
        button(one, "reject", "Reject", () => {
          if (deciding) return;
          rejecting = { id: one.id, text: "" };
          draw();
          controls.get(`${one.id}/reason`).focus();
        }),
      );
    }
    if (one.state === "proposed") {
      buttons.append(button(one, "later", "Put off", () => decide(one.id, "later", "The proposal is put off. Choose Put off under Show to find it again.")));
    } else {
      buttons.append(button(one, "back", "Take back", () => decide(one.id, "back", "The proposal waits for a decision again.")));
    }
    return buttons;
  }

  function drawReason(one) {
    const form = make("form");
    const label = make("label", "Why do you reject it?");
    const input = make("textarea");
    for (const [name, value] of [["id", "backlog-reason"], ["rows", "2"], ["required", ""], ["maxlength", "2000"]]) input.setAttribute(name, value);
    label.setAttribute("for", "backlog-reason");
    input.value = rejecting.text;
    input.addEventListener("input", () => { if (rejecting) rejecting.text = input.value; });
    controls.set(`${one.id}/reason`, input);
    const buttons = make("div", "", "buttons");
    buttons.append(button(one, "send", "Reject with this reason"), button(one, "cancel", "Cancel", () => {
      if (deciding) return;
      rejecting = null;
      draw();
      controls.get(`${one.id}/reject`)?.focus();
    }));
    form.append(label, input, buttons);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const reason = input.value.trim();
      if (reason === "") {
        say("Say first why you reject the proposal.");
        input.focus();
        return;
      }
      decide(one.id, "reject", "The proposal is rejected. Choose Rejected under Show to find it again.", { reason });
    });
    return form;
  }

  for (const id of ["backlog-sort", "backlog-repo", "backlog-state"]) $(id).addEventListener("change", draw);
  $("backlog-look").addEventListener("click", look);

  // A look by itself has ended, so there can be new proposals. A call that runs draws them anyway.
  const watch = startWatch(() => { if (!looking && !deciding) open(); });

  return { open: () => { watch.open(); return open(); } };
}
