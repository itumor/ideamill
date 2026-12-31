// Tickets that look like an open issue of the repo, and what the person chose for them. The server
// compares and stores; here are the words and the buttons.
import { issueAddress, issueName, nameOf } from "./plan.mjs";

const choices = [["create", "Create it"], ["leave", "Leave it out"], ["link", "Create it and link to the old one"]];

const effects = {
  create: "The ticket is created.",
  leave: "The ticket is not created. Tickets that wait for it wait for the old issue.",
  link: "The ticket is created and names the old issue.",
};

// leftOutOf returns the keys of the tickets that are not created. A report knows best: it has seen the
// repo. Without one the session has the stored choices, of which the server keeps only those that hold.
export function leftOutOf({ doubles }, report = null) {
  const list = report?.doubles ?? Object.entries(doubles ?? {}).map(([key, { choice }]) => ({ key, choice }));
  return new Set(list.filter(({ choice }) => choice === "leave").map(({ key }) => key));
}

// doublesOf returns what stands in the page about each double of a report.
export function doublesOf(report, plan) {
  return (report.doubles ?? []).map(({ key, number, title, choice }) => {
    const ticket = plan.tickets.find((one) => one.key === key);
    return {
      key, number, choice, name: ticket ? nameOf(ticket) : key, like: `looks like ${issueName({ repo: report.repo, number })}`, old: title,
      address: issueAddress({ repo: report.repo, number }), effect: effects[choice],
    };
  });
}

function make(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  if (className) element.className = className;
  return element;
}

// drawDoubles returns a section with three buttons for each double, and the buttons. They are no radio
// buttons, because there each press of an arrow key would already be a choice. chosen gets the double and the choice.
export function drawDoubles(doubles, chosen) {
  const section = make("section");
  const buttons = [];
  section.append(make("h4", "Tickets that look like an open issue"));
  for (const double of doubles) {
    const { key, name, like, old, address, effect } = double;
    const group = make("div", "", "double");
    group.setAttribute("role", "group");
    group.setAttribute("aria-label", `${name} ${like}`);
    const line = make("p", `${name} `, "said");
    const link = make(address ? "a" : "span", like);
    if (address) {
      link.setAttribute("href", address);
      link.setAttribute("target", "_blank"); // the page can hold edits that nobody saved
      link.setAttribute("rel", "noopener noreferrer");
    }
    line.append(link, `: ${old}`);
    const row = make("div", "", "buttons");
    for (const [choice, text] of choices) {
      const button = make("button", text);
      button.setAttribute("type", "button");
      button.setAttribute("aria-pressed", String(choice === double.choice));
      button.dataset.double = `${key} ${choice}`;
      button.addEventListener("click", () => chosen(double, choice));
      buttons.push(button);
      row.append(button);
    }
    group.append(line, row, make("p", effect));
    section.append(group);
  }
  return { section, buttons };
}
