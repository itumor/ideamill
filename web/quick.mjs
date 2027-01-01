// The rules of the chat "Quick start". Nothing here touches the page or the server.

// quickHash is the address of a new chat, and with an id the one of that chat.
export const quickHash = (id = "") => `#/quick${id ? `/${id}` : ""}`;

// quickID returns the id in the address of a chat, "" for a new one, or null if the address is not one of a chat.
export function quickID(hash) {
  const found = /^#\/quick(?:\/(.*))?$/.exec(hash);
  return found ? found[1] ?? "" : null;
}

export const askEvery = 2000; // milliseconds between two looks at a run that works
const titleLimit = 200; // characters, as the server counts them

// titleOf returns the first line that says something, as the title of the session.
export function titleOf(text) {
  const line = text.split(/[\r\n]+/).map((one) => one.trim()).find(Boolean) ?? "";
  return [...line].slice(0, titleLimit).join("").trim();
}

// textOf returns what the person typed for the newest run. Sessions of older versions have it in another place.
export const textOf = (session) =>
  session.quick_text?.latest || session.quick_inputs?.latest?.text || session.messages?.find(({ role }) => role === "person")?.text || "";

const names = new Map([
  ["repo", "Repo"], ["interview", "Brief"], ["plan", "Plan"], ["code", "Code"], ["assumptions", "Assumptions"],
  ["requirements", "Requirements"], ["design", "Design"], ["review", "Review"], ["improve", "Improvement"],
]);

// stepLines returns {key, state, name, text} for each step that began. state is working, done or problem. The run names no
// problem of a step that is only a help, so a step is a problem only if the run ended at it.
export function stepLines(run) {
  const begun = (run?.steps ?? []).filter(({ began }) => began);
  const cut = ["dropped", "failed", "stopped"].includes(run?.state);
  return begun.map((step, i) => {
    const state = cut && i === begun.length - 1 ? "problem" : step.ended ? "done" : "working";
    return { key: `step-${step.name}`, state, name: names.get(step.name) ?? step.name, text: step.says || (state === "working" ? "Working on it" : "") };
  });
}

const count = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

// endingOf returns what the chat says at the end of a run, or "" while it works. plan is the one of the session.
export function endingOf(run, plan) {
  switch (run?.state) {
    case "ready":
      return `The plan is ready, with ${count(plan?.epics?.length ?? 0, "epic")} and ${count(plan?.tickets?.length ?? 0, "ticket")}. Look at the roadmap below: nothing is approved or published before you press its button.`;
    case "dropped":
      return `Ideamill advises against this idea: ${run.reason}`;
    case "failed":
    case "stopped":
      return run.reason ?? "";
  }
  return "";
}

// The messages with which the person went on, the oldest first. The newest one belongs to the run that the chat shows.
const wentOn = (session) => Object.entries(session?.quick_changes ?? {}).sort(([a], [b]) => a - b).map(([, change]) => change);

// changeLines says in a few lines what a message did to the plan: {key, state, text}. Without a change of a plan there is none.
export function changeLines(change) {
  if (!change?.applied) return [];
  const names = (tickets) => tickets.map(({ key, title }) => title?.trim() || key).join("; ");
  const kinds = [["new", "New", change.new], ["changed", "Changed", change.changed], ["removed", "Removed", change.removed]].filter(([, , tickets]) => tickets?.length);
  const lines = kinds.map(([key, word, tickets]) => ({ key, state: "change", text: `${word}: ${names(tickets)}.` }));
  if (!lines.length) lines.push({ key: "same", state: "change", text: "No ticket changed." });
  (change.left_out ?? []).forEach(({ wish, why }, i) => lines.push({ key: `left-${i}`, state: "change", text: `Not done: “${wish}”. ${why}` }));
  return lines;
}

// newestChanges returns the changeLines for the run that the chat shows.
export const newestChanges = (session) => changeLines(wentOn(session).at(-1));

// earlierLines returns what stands above the newest message: for each run before it the text, what it changed, its ending and
// its card. A line with a card has it in card, together with its plan.
export function earlierLines(session) {
  const all = wentOn(session);
  return all.flatMap(({ text, state, reason, card, plan }, i) => {
    const ending = state === "ready"
      ? `The plan was ready, with ${count(plan?.epics?.length ?? 0, "epic")} and ${count(plan?.tickets?.length ?? 0, "ticket")}.`
      : endingOf({ state, reason }, plan);
    return [
      ...(text ? [{ key: "person", state: "person", text }] : []),
      ...changeLines(all[i - 1]),
      ...(ending ? [{ key: "ending", state: "ending", text: ending }] : []),
      ...(card && plan ? [{ key: "card", state: "earlier", text: "", card: { ...card, plan } }] : []),
    ].map((line) => ({ ...line, key: `turn-${i}-${line.key}`, name: "", quiet: true }));
  });
}

// hasNews tells whether the session has to be read again, because a step ended in a chat that changes its plan.
export const hasNews = (session, before, now) => {
  const ended = (run) => (run?.steps ?? []).filter((step) => step.ended).length;
  return wentOn(session).length > 0 && ended(before) !== ended(now);
};

// canGoOn tells whether the run can go on where it ended.
export const canGoOn = (run) => run?.state === "failed" || run?.state === "stopped";

// chatsOf returns the Quick starts in the list of the server, the newest first, without the archived ones.
export const chatsOf = (sessions) =>
  sessions.filter((one) => one.quick_state && !one.archived).sort((a, b) => Date.parse(b.created) - Date.parse(a.created));

const states = new Map([["running", "works"], ["ready", "ready"], ["dropped", "advised against"], ["failed", "failed"], ["stopped", "stopped"]]);
export const stateName = (state) => states.get(state) ?? state;

// isAtEnd tells whether the newest line of a scrolled box is in view, give or take a line.
export const isAtEnd = ({ scrollHeight, scrollTop, clientHeight }) => scrollHeight - scrollTop - clientHeight < 40;
