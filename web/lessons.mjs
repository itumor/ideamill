// The rules: what Ideamill learned from tickets that got stuck. A person accepts, rejects or turns off each rule, and
// only accepted ones get into the next plans. The server is only asked when the page is opened.
import { decideLesson, lookForLessons, readLessons } from "./sessions.mjs";

const states = ["proposed", "accepted", "off", "rejected"];
const stateNames = { proposed: "Not decided", accepted: "Accepted: the next plans follow it", off: "Turned off", rejected: "Rejected" };
const causeNames = { gone: "its issue is gone", closed: "closed without a merge", refused: "its pull request was refused", given_up: "the factory stopped" };
const partNames = {
  goal: "goal", build: "things to build", acceptance: "criteria", tests: "tests", not_in: "limits", after: "what it waits for",
  risk: "risk", open: "open questions", covers: "link to the brief",
};

// ordered returns the rules, given the oldest first: those that wait for a decision come first, and the newest first among equals.
export const ordered = (rules) => rules.toReversed().sort((a, b) => states.indexOf(a.state) - states.indexOf(b.state));

const tickets = (count) => (count === 1 ? "1 ticket" : `${count} tickets`);

// countText says how the tickets before or after a rule did.
export function countText({ at_once: atOnce, stuck }) {
  if (atOnce + stuck === 0) return "no ticket has a result yet";
  return `${atOnce} of ${tickets(atOnce + stuck)} merged at once, ${stuck} got stuck`;
}

// groupText says what the tickets with the same result have in common.
export function groupText(group) {
  if (group.tickets === 0) return "none yet";
  const listed = (counts, names) => Object.entries(counts).sort(([, a], [, b]) => b - a).map(([key, count]) => `${names[key] ?? key} (${count})`).join(", ");
  const parts = [`${tickets(group.tickets)}, on average score ${group.score}, ${group.build} things to build and ${group.acceptance} criteria`];
  const missing = listed(group.missing, partNames);
  const causes = listed(group.causes, causeNames);
  if (missing) parts.push(`Weak or missing: ${missing}`);
  if (causes) parts.push(`Why: ${causes}`);
  return parts.join(". ");
}

// ticketText names a ticket that shows a rule, with its result.
export function ticketText({ id, title, outcome, cause }) {
  const result = outcome === "stuck" ? `got stuck${cause ? `: ${causeNames[cause] ?? cause}` : ""}` : "merged at once";
  return `${title} (${id}), ${result}`;
}

const $ = (id) => document.getElementById(id);

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

// startLessons connects the controls. The result's open reads the rules and shows them.
export function startLessons() {
  let rules = null; // null until they were read
  let reading = 0; // counts what changes the list, so that a slow old answer does not win
  let looking = false;
  let deciding = false;
  let buttons = []; // {id, element} of the rules, to keep the focus

  function say(problem, news = "") {
    $("lessons-problem").textContent = problem;
    $("lessons-working").textContent = news || (looking ? "Ideamill is looking for rules. This can take a few minutes." : "");
  }

  function take(answer) {
    rules = answer.rules;
    $("lessons-comparison").hidden = answer.comparison.at_once.tickets + answer.comparison.stuck.tickets === 0;
    $("lessons-at-once").textContent = groupText(answer.comparison.at_once);
    $("lessons-stuck").textContent = groupText(answer.comparison.stuck);
    draw();
  }

  // load reads the rules again. An error goes to the caller.
  async function load() {
    const turn = ++reading;
    const answer = await readLessons();
    if (turn === reading) take(answer);
    return answer;
  }

  async function open() {
    say("");
    try {
      await load();
    } catch (error) {
      say(error.message);
    }
  }

  async function look() {
    if (looking) return;
    looking = true;
    $("lessons-look").setAttribute("aria-disabled", "true");
    say("");
    const known = new Set(rules?.map(({ id }) => id));
    let problem = "";
    let news = "";
    try {
      const answer = await lookForLessons();
      const count = answer.rules.filter(({ id }) => !known.has(id)).length;
      news = !rules ? "Ideamill has looked for rules." : count === 0 ? "The tickets show no new rule." : count === 1 ? "1 new rule waits for you." : `${count} new rules wait for you.`;
      await load(); // what was decided meanwhile can be newer than that answer
    } catch (error) {
      problem = error.message;
    }
    looking = false;
    $("lessons-look").removeAttribute("aria-disabled");
    say(problem, news);
  }

  // decide sends one decision at a time, so a double click sends one.
  async function decide(id, decision, done) {
    if (deciding) return;
    deciding = true;
    markBusy();
    say("");
    try {
      const answer = await decideLesson(id, decision);
      reading++; // an answer that is on its way does not know this decision
      deciding = false;
      take(answer);
      say("", done);
    } catch (error) {
      deciding = false;
      markBusy();
      if (error.status === 409) await open(); // it was decided in another window, or there are too many
      say(error.message);
    }
  }

  // markBusy keeps the buttons enabled for the focus; decide does nothing while a call runs.
  function markBusy() {
    for (const { element } of buttons) {
      if (deciding) element.setAttribute("aria-disabled", "true");
      else element.removeAttribute("aria-disabled");
    }
  }

  function draw() {
    const focused = buttons.find(({ element }) => element === document.activeElement)?.id;
    buttons = [];
    $("lessons-list").replaceChildren(...ordered(rules).map(drawRule));
    $("lessons-none").hidden = rules.length > 0;
    markBusy();
    // The old button is gone, and the focus with it.
    if (focused) (buttons.find(({ id }) => id === focused)?.element ?? $("lessons-title")).focus({ preventScroll: true });
  }

  function drawRule(rule) {
    const item = make("li");
    const shownBy = make("ul");
    shownBy.append(...rule.tickets.map((ticket) => make("li", ticketText(ticket))));
    const actions = make("div", "", "buttons");
    const add = (text, decision, done) => {
      const element = make("button", text);
      element.setAttribute("type", "button");
      element.setAttribute("aria-label", `${text}: ${rule.text}`);
      element.addEventListener("click", () => decide(rule.id, decision, done));
      buttons.push({ id: rule.id, element });
      actions.append(element);
    };
    const accepted = "The rule is accepted. The next plans follow it.";
    if (rule.state === "accepted") add("Turn off", "off", "The rule is turned off. The next plans do not get it.");
    else add(rule.state === "off" ? "Turn on" : "Accept", "accept", accepted);
    if (rule.state === "proposed") add("Reject", "reject", "The rule is rejected. It stays in the list and is not proposed again.");
    item.append(
      make("h3", rule.text), make("p", stateNames[rule.state] ?? rule.state, "who"),
      make("p", "These tickets show it", "who"), shownBy,
      make("p", `Before, in plans without the rule: ${countText(rule.before)}.`), make("p", `After, in plans with the rule: ${countText(rule.after)}.`),
      actions,
    );
    return item;
  }

  $("lessons-look").addEventListener("click", look);

  return { open };
}
