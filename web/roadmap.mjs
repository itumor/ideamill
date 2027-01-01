// The rules of the card at the end of a Quick start: what it shows, what its button does, and when it asks once more.
// Nothing here touches the page or the server.
import { withoutStars } from "./bold.mjs";
import { acceptedBy, lackText } from "./decisions.mjs";
import { leftOutOf } from "./doubles.mjs";
import { plainWords, pointTitle, splitAssumptions, wordsIn as same } from "./interview.mjs";
import { fullName, nameProblem } from "./newrepo.mjs";
import { issueAddress, issueName, nameOf, trackerOf } from "./plan.mjs";
import { progressOf, readersOf } from "./publish.mjs";

const whyMark = " Why: "; // internal/interview puts it between an assumption and its reason
const openPointMark = "Open point: "; // internal/session starts a risk with it that only a person decides

const count = (n, one, more = `${one}s`) => `${n} ${n === 1 ? one : more}`;
const filled = (list) => (list ?? []).filter((text) => text.trim() !== "");
const listsOf = (plan) => ({ milestones: plan?.milestones ?? [], epics: plan?.epics ?? [], tickets: plan?.tickets ?? [] });

// roadmapOf returns the milestones in order, each with its epics, and those with their tickets in the order of the work.
// Epics without a milestone of the plan come last, in a group without a title.
export function roadmapOf(plan, waves) {
  const { milestones, epics, tickets } = listsOf(plan);
  const order = (waves ?? []).flat();
  const at = ({ key }) => (order.includes(key) ? order.indexOf(key) : order.length);
  const epicOf = (epic) => ({ ...epic, tickets: tickets.filter((ticket) => ticket.epic === epic.key).sort((a, b) => at(a) - at(b)) });
  const known = new Set(milestones.map(({ key }) => key));
  return [
    ...milestones.map((one) => ({ title: one.title, goal: one.goal ?? "", epics: epics.filter(({ milestone }) => milestone === one.key).map(epicOf) })),
    { title: "", goal: "", epics: epics.filter(({ milestone }) => !known.has(milestone)).map(epicOf) },
  ].filter((group) => group.title || group.epics.length);
}

// blockedText says that no ticket can be built, and why. missing is what readMissing of release.mjs returns. With lack, see
// withLack of decisions.mjs, it has only the numbers.
export function blockedText({ text, more, unread, lack }) {
  if (lack) return `No ticket can be built yet: ${lackText(lack)}.`;
  return [
    "No ticket can be built yet.",
    `${unread ? "" : "Missing first: "}${text}`,
    more ? `After that ${count(more, "more thing is", "more things are")} missing.` : "",
  ].filter(Boolean).join(" ");
}

// readyText says how many tickets can be built as they are, or "" if the server gave no scores. While something is missing for
// the specification as a whole, it says that instead, because then Proofmill gets no ticket.
export function readyText({ plan, scores }, missing = null) {
  if (missing) return blockedText(missing);
  if (!scores) return "";
  const ready = scores.filter(({ result }) => result === "ready").length;
  return `${ready} of ${count(listsOf(plan).tickets.length, "ticket is", "tickets are")} ready to be built.`;
}

const withReason = (assumption) => {
  const [text, ...why] = assumption.split(whyMark);
  return { text: plainWords(text), why: why.join(whyMark) };
};

// assumptionsOf returns {text, why} for each assumption of the brief that is no small choice. why is "" if none is known.
// choices is what smallChoices of interview.mjs returns.
export const assumptionsOf = (brief, choices = []) => filled(splitAssumptions(brief?.assumptions, choices).assumed).map(withReason);

// choicesOf returns the same for what Ideamill chose for small questions.
export const choicesOf = (brief, choices = []) => filled(splitAssumptions(brief?.assumptions, choices).chosen).map(withReason);

// openPointsOf returns {text, title, tickets} for each point that only a person decides: those of the brief, and the questions that
// stayed open in tickets. tickets has the names of the tickets with it. groups is same_questions of the session: the questions
// of a group are one point, in the words of the first one that is open. notes is
// point_notes of the session: title says what the point is about, and is missing if nobody knows.
export function openPointsOf(brief, plan, groups = {}, notes = {}) {
  const groupOf = new Map(Object.values(groups ?? {}).flatMap((texts) => texts.map((text) => [same(text), texts.map(same)])));
  const points = new Map();
  const add = (text, ticket) => {
    const group = groupOf.get(same(text)) ?? [];
    const key = group[0] ?? same(text);
    const rank = group.indexOf(same(text));
    if (!points.has(key)) points.set(key, { text: plainWords(text.trim()), rank, tickets: [] });
    const point = points.get(key);
    if (rank < point.rank) Object.assign(point, { text: plainWords(text.trim()), rank });
    // A ticket can have more than one question of a group.
    if (ticket && !point.tickets.includes(ticket)) point.tickets.push(ticket);
  };
  for (const risk of filled(brief?.risks)) if (risk.startsWith(openPointMark)) add(risk.slice(openPointMark.length));
  for (const ticket of listsOf(plan).tickets) for (const text of filled(ticket.open)) add(text, ticket);
  return [...points.values()].map(({ text, tickets }) => {
    const title = pointTitle(text, notes);
    return { text, ...(title && { title }), tickets: tickets.map(nameOf) };
  });
}

// pointsText says how many open points there are, and what those are about that have a title.
function pointsText(points) {
  if (!points.length) return "No open point is left that only you can decide.";
  const titles = points.flatMap(({ title }) => title ?? []);
  const text = `${count(points.length, "open point is", "open points are")} left that only you can decide`;
  if (!titles.length) return `${text}.`;
  const names = withoutStars(titles.join("; "));
  return `${text}${titles.length < points.length ? ", among them" : ""}: ${names}${/[?!]$/.test(names) ? "" : "."}`;
}

// decisionsText says how the open decisions can be settled. How many there are stands in readyText if that has the numbers.
function decisionsText(view, missing) {
  const { decisions = 0 } = view.lacking ?? {};
  const all = missing?.lack ? "" : `${count(decisions, "decision is", "decisions are")} open. `;
  if (!decisions) return missing?.lack ? "" : "No decision is open.";
  const n = acceptedBy(view);
  return `${all}${n ? `Accept ${n === 1 ? "the recommendation" : `all ${n} recommendations`} with one press, or answer` : "Answer"} in a message.`;
}

// summaryText says in short what the card shows, to be read aloud, or "" without a card. It has numbers and the
// titles of the open points, no names of tickets, and what is missing first if the specification is not ready. session has the brief, and report is the plan with its scores.
// decisions is the view of decisions.mjs; with it the open points are decisions like the others.
export function summaryText({ session, report, missing, decisions } = {}) {
  if (!report?.plan) return "";
  const { milestones, epics, tickets } = listsOf(report.plan);
  return [
    `The roadmap has ${count(milestones.length, "milestone")}, ${count(epics.length, "epic")} and ${count(tickets.length, "ticket")}.`,
    readyText(report, missing),
    decisions ? decisionsText(decisions, missing) : pointsText(openPointsOf(session?.brief, report.plan, session?.same_questions, session?.point_notes)),
  ].filter(Boolean).join(" ");
}

// targetText says to which repo the issues go and who can read them. target.public is missing if nobody knows.
export function targetText({ repo, public: open }) {
  if (!repo) return "No repo is chosen yet. Name one that exists, or create a new one.";
  const readers = typeof open === "boolean" ? readersOf({ repo, public: open })
    : "Ideamill could not find out who can read them. It looks again before it creates anything.";
  return `The issues go to ${repo} on ${trackerOf(repo)}. ${readers}`;
}

const progress = ({ issues, doubles }, plan) => progressOf({ plan: listsOf(plan), issues, doubles });

// buttonText names exactly what the button does, or is "" if it can do nothing. session has the issues, the stage and the
// choices, report is the plan with its hash, target the repo, and wanted the new repo to create if there is none, or null.
export function buttonText({ session, report, target, wanted = null }) {
  const fresh = !target?.repo && wanted && !nameProblem(wanted);
  if (!report?.plan_sha256 || !(target?.repo || fresh) || target?.problem || report.problems?.length || session.stage === "published") return "";
  const { done, total } = progress(session, report.plan);
  if (!total) return "";
  if (fresh) return `Create the ${fullName(wanted)} and ${count(total, "issue")} in it`;
  if (!done) return `Create ${count(total, "issue")} in ${target.repo}`;
  // After a break, or when the plan changed after it was published.
  return done < total ? `Create the other ${count(total - done, "issue")} in ${target.repo}` : `Bring ${count(total, "issue")} in ${target.repo} up to date`;
}

// stateText says how many issues exist, or "" before the first one.
export function stateText({ session, report, working }) {
  const { done, total } = progress(session, report?.plan);
  const there = `${done} of ${count(total, "issue exists", "issues exist")}`;
  if (working === "approve") return "Ideamill is storing your approval.";
  if (working === "create") return "Ideamill is creating the repo and its first files. This takes a few seconds.";
  if (working === "look") return "Ideamill is looking at what is in the repo already. Nothing is written yet.";
  if (working === "choose") return "Ideamill is storing your choice.";
  if (working === "repo") return "Ideamill is reading the repo.";
  if (working === "send") return `Ideamill is creating the issues: ${there}. ${done === total ? "Texts and links follow." : "Each takes a few seconds."}`;
  if (session.stage === "published") return `The plan is published: ${there}. Each epic and ticket above links to its issue.`;
  return done ? `${there}. The button goes on, and nothing is created twice.` : "";
}

// issuesText says what the button does with the issues that exist, by the rules of publishing, or "" without one.
export function issuesText({ session, report }) {
  const there = Object.entries(session?.issues ?? {}).filter(([, { number }]) => number > 0);
  if (!report?.plan || !there.length || session.stage === "published") return "";
  const { epics, tickets } = listsOf(report.plan);
  const keys = new Set([...epics, ...tickets].map(({ key }) => key));
  const { done, total } = progress(session, report.plan);
  const gone = there.filter(([key]) => !keys.has(key)).map(([, issue]) => issueName(issue));
  return [
    total > done ? `${count(total - done, "issue is", "issues are")} missing and will be created.` : "No issue is missing.",
    done ? `${count(done, "issue exists and gets", "issues exist and get")} the new text. One that a person edited, closed or deleted is left alone.` : "",
    gone.length ? `${count(gone.length, "issue belongs", "issues belong")} to what is no longer in the plan: ${gone.join(", ")}. Ideamill closes none, so ${gone.length === 1 ? "it stays" : "they stay"} open until you close ${gone.length === 1 ? "it" : "them"}.` : "",
  ].filter(Boolean).join(" ");
}

// earlierCardOf returns what an earlier card shows again, from what was stored of it. Its button does nothing any more.
export function earlierCardOf(card) {
  const { plan, repo, stage, assumptions, risks, waves, results, issues, doubles } = card;
  const scores = Object.entries(results ?? {}).map(([key, result]) => ({ key, result }));
  const session = { stage, issues, doubles };
  return {
    session, brief: { assumptions, risks }, report: { plan, waves, scores },
    button: buttonText({ session, report: { plan, plan_sha256: "earlier" }, target: { repo } }) || "Create the issues",
  };
}

// canHaveNewRepo: neither a repo nor issues belong to the session, so the card offers to create one.
export const canHaveNewRepo = ({ session, report, target }) =>
  Boolean(report) && !target?.repo && Object.keys(session?.issues ?? {}).length === 0;

// surpriseOf returns what the dry run found and the card did not show, or null: {doubles, open}. doubles are the tickets that
// look like an old issue for which no choice is stored, and open says that everybody can read the repo.
export function surpriseOf(dry, target, session) {
  const doubles = (dry.doubles ?? []).filter(({ key, number }) => session.doubles?.[key]?.number !== number);
  const open = dry.public === true && target.public !== true;
  return doubles.length || open ? { doubles, open } : null;
}

// markOf returns {text, address} for what stands behind an epic or a ticket: its issue, or the old one that it was left to.
export function markOf(key, { issues, doubles }) {
  const issue = issues?.[key];
  if (issue?.number > 0) return { text: `issue ${issueName(issue)}`, address: issueAddress(issue) };
  if (!leftOutOf({ doubles }).has(key)) return null;
  return { text: `left out for issue ${issueName(doubles[key])}`, address: issueAddress(doubles[key]) };
}

// leftAlone says what publishing did not do although the plan has it, or "".
export function leftAlone({ not_linked: links = [], missing = [], edited = [], closed = [] }) {
  const parts = [
    links.length ? `${count(links.length, "link was", "links were")} not accepted` : "",
    missing.length ? `${count(missing.length, "issue is", "issues are")} no longer in the repo and not created again` : "",
    edited.length ? `${count(edited.length, "issue keeps", "issues keep")} a text that a person wrote` : "",
    closed.length ? `${count(closed.length, "issue is", "issues are")} closed and not opened again` : "",
  ].filter(Boolean);
  return parts.length ? `Left alone: ${parts.join("; ")}.` : "";
}
