// What an instruction would change in the plan: for each ticket what is there now, what would be
// there, and the choice between the two. plan.mjs asks for the changes and sends the taken ones.

export const count = (n, one, more) => `${n} ${n === 1 ? one : more}`;
export const nameOf = ({ title, key }) => `${title.trim() || "Without a title"} (${key || "no key"})`;

export const listFields = [["build", "What to build"], ["acceptance", "Acceptance criteria"], ["tests", "Tests"], ["not_in", "Not in this ticket"], ["open", "Open questions"]];

const oldOf = (plan, change) => plan.tickets.find(({ key }) => key === change.key);

// titleOf says in one line what a change does.
export function titleOf(plan, change) {
  if (change.kind === "add") return `New ticket: ${nameOf(change.tickets[0])}`;
  const name = nameOf(oldOf(plan, change));
  if (change.kind === "take_out") return `Take out: ${name}`;
  if (change.kind === "split") return `Split: ${name} into ${change.tickets.length} tickets`;
  return `Change: ${name}`;
}

// textsOf returns the fields of a ticket as [title, lines]. tickets are those that `after` can name.
function textsOf(plan, tickets, ticket) {
  const line = (text) => (text.trim() ? [text] : []);
  const waits = ticket.after.map((key) => {
    const other = tickets.find((one) => one.key === key);
    return other ? nameOf(other) : key;
  });
  return [
    ["Title", line(ticket.title)],
    ["Epic", line(plan.epics.find(({ key }) => key === ticket.epic)?.title || ticket.epic)],
    ["Goal", line(ticket.goal)],
    ...listFields.map(([field, title]) => [title, ticket[field]]),
    ["Waits for", waits],
    ["Risk", line(ticket.risk)],
    ["Covers of the scope", ticket.covers],
  ];
}

// differences returns the tickets of a change as {name, fields}, each field with its lines now
// and then. A field that stays the same is left out. now is null for a new ticket, then is
// null for one that goes away.
export function differences(plan, change, changes = [change]) {
  const later = [...changes.flatMap(({ tickets }) => tickets), ...plan.tickets];
  const old = change.kind === "add" ? null : oldOf(plan, change);
  const pairs = change.tickets.length ? change.tickets.map((ticket, i) => [i === 0 ? old : null, ticket]) : [[old, null]];
  return pairs.map(([before, after]) => {
    const now = before && textsOf(plan, plan.tickets, before);
    const then = after && textsOf(plan, later, after);
    const fields = (now ?? then).map(([title], i) => ({ title, now: now && now[i][1], then: then && then[i][1] }));
    return {
      name: nameOf(after ?? before),
      fields: fields.filter((f) => (f.now && f.then ? JSON.stringify(f.now) !== JSON.stringify(f.then) : (f.now ?? f.then).length > 0)),
    };
  });
}

// effectsOf says what a change does besides the text of its ticket. issues and hand hold keys.
export function effectsOf(plan, change, changes = [change], { issues = [], hand = [] } = {}) {
  const texts = [];
  const { kind, key } = change;
  if (hand.includes(key)) texts.push("You edited this ticket by hand.");
  const waiting = kind === "add" ? [] : plan.tickets.filter((t) => t.key !== key && t.after.includes(key)).map(nameOf).join(", ");
  if (waiting && kind === "take_out") texts.push(`Will not wait for it any more: ${waiting}.`);
  if (waiting && kind === "split") texts.push(`Will wait for all parts: ${waiting}.`);
  if (kind === "take_out") {
    const { epic } = oldOf(plan, change);
    const out = changes.filter((c) => c.kind === "take_out").map((c) => c.key);
    const found = plan.epics.find((e) => e.key === epic);
    if (found && plan.tickets.every((t) => t.epic !== epic || out.includes(t.key))) texts.push(`The epic ${found.title || epic} goes too when no ticket is left in it.`);
    for (const point of oldOf(plan, change).open) texts.push(`This question goes too, unless another ticket still asks it: ${point}`);
    if (issues.includes(key)) texts.push("Its issue on GitHub stays.");
  }
  for (const item of change.drops) texts.push(`Leaves the scope, unless another ticket still covers it: ${item}`);
  return texts;
}

export function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

export function makeList(tag, items) {
  const list = make(tag);
  list.append(...items.map((item) => make("li", item, "said")));
  return list;
}

// drawSide shows one side of a field. tag marks the lines that the other side does not have:
// del and ins can be told apart without colours.
function drawSide(title, lines, other, tag) {
  const side = make("div");
  side.append(make("p", title, "who"));
  if (!lines.length) side.append(make("p", "Nothing", "empty"));
  else {
    const list = make("ul");
    list.append(...lines.map((line) => {
      const item = make("li", "", "said");
      item.append(other.includes(line) ? line : make(tag, line));
      return item;
    }));
    side.append(list);
  }
  return side;
}

function drawTicket({ name, fields }, withName) {
  const parts = withName ? [make("h6", name)] : [];
  for (const { title, now, then } of fields) {
    parts.push(make("p", title, "field"));
    const sides = make("div", "", "sides");
    if (now) sides.append(drawSide("Now", now, then ?? [], "del"));
    if (then) sides.append(drawSide(now ? "Then" : "New", then, now ?? [], "ins"));
    parts.push(sides);
  }
  return parts;
}

// drawLeftOut returns the elements for the wishes that no change fulfils: none if there are none.
export function drawLeftOut(leftOut) {
  if (!leftOut.length) return [];
  const box = make("div", "", "change");
  box.setAttribute("role", "status"); // without changes nothing else tells a screen reader the result
  const list = make("ul");
  list.append(...leftOut.map(({ wish, why }) => {
    const item = make("li", "", "said");
    item.append(make("q", wish), ` ${why}`);
    return item;
  }));
  box.append(make("h5", "Not done"), list);
  return [box];
}

// drawChanges returns the elements for all changes, and mark, which shows the choices again.
// chosen maps the number of a change to true or false; choose gets a new choice.
export function drawChanges(plan, changes, keys, chosen, choose) {
  const buttons = [];
  const nodes = changes.map((change, i) => {
    const title = titleOf(plan, change);
    const box = make("div", "", "change");
    box.setAttribute("role", "group");
    box.setAttribute("aria-label", title);
    box.append(make("h5", title));
    const effects = effectsOf(plan, change, changes, keys);
    if (effects.length) box.append(makeList("ul", effects));
    for (const ticket of differences(plan, change, changes)) box.append(...drawTicket(ticket, change.kind === "split"));
    const row = make("div", "", "buttons");
    for (const [text, taken] of [["Take over", true], ["Leave it", false]]) {
      const button = make("button", text);
      button.setAttribute("type", "button");
      button.setAttribute("aria-label", `${text}: ${title}`);
      button.addEventListener("click", () => choose(i, taken));
      buttons.push([button, i, taken]);
      row.append(button);
    }
    box.append(row);
    return box;
  });
  function mark(working) {
    for (const [button, i, taken] of buttons) {
      button.setAttribute("aria-pressed", String(chosen.get(i) === taken));
      if (working) button.setAttribute("aria-disabled", "true");
      else button.removeAttribute("aria-disabled");
    }
  }
  return { nodes, mark };
}
