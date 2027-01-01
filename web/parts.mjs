// The list "Parts of this idea" below the name of an idea: one link for each part that the page shows now. Parts come and
// go after answers of the server, so the list follows the attribute hidden of each part and not only show.
import { makeLink } from "./quality.mjs";

// The parts in the order of the page. The title of each has the id with "-title". Interview and brief are never hidden.
export const partNames = [
  "repo", "start", "chat", "brief", "plan", "settle", "code", "writespec", "requirements", "details", "norequirement", "design", "trace",
  "quality", "revisions", "publish", "release", "progress", "feedback", "specification",
];

const $ = (id) => document.getElementById(id);

// startParts returns show, which draws the list for a session, or empties it for null.
export function startParts() {
  let shown = null; // id of the session
  let entries = []; // {name, title, item, link} of each part, also of a hidden one

  const isShown = ({ name }) => !$(name)?.hidden;

  function show(session) {
    const id = session?.id ?? null;
    if (id !== shown) {
      shown = id;
      open(false);
      entries = id === null ? [] : partNames.map((name) => makeEntry(id, name));
      $("parts-list").replaceChildren(...entries.map(({ item }) => item));
    }
    follow();
  }

  function makeEntry(id, name) {
    const title = `${name}-title`;
    const item = document.createElement("li");
    const link = makeLink(id, () => {
      open(false); // first, because the open list takes room at the top of the window
      return title;
    }, $(title).textContent);
    item.append(link);
    return { name, title, item, link };
  }

  // follow hides the links of hidden parts. The links stay in the page, so the one with the focus keeps it. If its part goes
  // away, or the part that has the focus itself, the nearest one that is left gets it.
  function follow() {
    const focused = document.activeElement;
    const leaving = entries.filter((entry) => !entry.item.hidden && !isShown(entry));
    const link = leaving.find((entry) => entry.link === focused);
    const part = leaving.find(({ name }) => focused && $(name)?.contains?.(focused));
    for (const entry of entries) entry.item.hidden = !isShown(entry);
    if (link) nearest(link)?.link.focus();
    else if (part) $(nearest(part)?.title)?.focus();
  }

  // nearest returns the next entry with a part that is shown, or the last one before.
  function nearest(entry) {
    const at = entries.indexOf(entry);
    return entries.slice(at).find(isShown) ?? entries.slice(0, at).findLast(isShown);
  }

  // open unfolds the list in a narrow window. In a wide one it is always open and the button is not there.
  function open(on) {
    $("parts-open").setAttribute("aria-expanded", String(on));
    measure();
  }

  // measure tells app.css how much of the window the bar takes, so that nothing scrolls below it.
  function measure() {
    document.documentElement?.style?.setProperty("--bar", `${$("bar").offsetHeight}px`);
  }

  const isOpen = () => $("parts-open").getAttribute("aria-expanded") === "true";
  $("parts-open").addEventListener("click", () => open(!isOpen()));
  $("parts").addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || !isOpen()) return;
    $("parts-open").focus(); // before the link with the focus is gone
    open(false);
  });

  if (globalThis.MutationObserver) {
    const observer = new MutationObserver(follow);
    for (const name of partNames) if ($(name)) observer.observe($(name), { attributes: true, attributeFilter: ["hidden"] });
  }
  // The bar also grows with the line of step.mjs and with a narrow window.
  if (globalThis.ResizeObserver) new ResizeObserver(measure).observe($("bar"));

  return { show };
}
