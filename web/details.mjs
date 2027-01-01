// The requirements that nobody asked for and that are only a careful detail. The model names them with a reason; the page
// lists them below the requirements, and a person can say that nobody needs one of them.
import { refuseDetail } from "./sessions.mjs";

const words = (text) => String(text).split(/\s+/).filter(Boolean).join(" ");

// detailsOf returns [{id, text, statement, protects, reason}] by number. An entry counts only for the text that the
// requirement had when it was written, while its statement is there, and not after a person took it away.
export function detailsOf({ specs, statements, details }) {
  const requirements = Object.values(specs ?? {}).flatMap((spec) => spec.requirements ?? []);
  return Object.entries(details ?? {})
    .filter(([id, { text, statement, reason, refused }]) => {
      const source = statements?.[statement];
      return !refused && words(reason ?? "") && source && !source.gone &&
        requirements.some((one) => one.id === id && !one.from?.length && words(one.text) === words(text));
    })
    .map(([id, { text, statement, reason }]) => ({ id, text, statement, protects: statements[statement].text, reason }))
    .sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1)));
}

const hasSpec = (session) => Boolean(session?.plan) && Object.keys(session.specs ?? {}).length > 0;

const $ = (id) => document.getElementById(id);

function make(tag, text = "") {
  const element = document.createElement(tag);
  if (text) element.textContent = text;
  return element;
}

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

// startDetails returns show, which draws a session, or puts it away for null. changed gets the session after the person took
// an entry away.
export function startDetails(changed) {
  let shown = ""; // id of the session
  let drawn = ""; // what the list shows, so that an equal one keeps the focus
  let sending = false;

  function show(session) {
    const id = session?.id ?? "";
    if (id !== shown) say(""); // what was said is about another session
    shown = id;
    const list = hasSpec(session) ? detailsOf(session) : [];
    const signature = JSON.stringify([id, list]);
    if (signature !== drawn) {
      drawn = signature;
      $("details-list").replaceChildren(...list.map((one) => drawDetail(id, one)));
    }
    $("details-list").hidden = !list.length;
    $("details-help").hidden = !list.length;
    // After the last entry is gone, what was said about it stays readable.
    $("details").hidden = !list.length && !$("details-done").textContent;
  }

  function say(done, problem = "") {
    write("details-done", done);
    write("details-problem", problem);
  }

  function drawDetail(id, { id: number, text, statement, protects, reason }) {
    const item = make("li");
    const button = make("button", "Nobody needs this");
    button.setAttribute("type", "button");
    button.setAttribute("aria-label", `Nobody needs this: ${number}`);
    button.addEventListener("click", () => refuse(id, number));
    item.append(make("strong", number), `: ${text}`, make("p", `Reason: ${reason}`), make("p", `Protects ${statement}: ${protects}`), button);
    return item;
  }

  // refuse takes one entry away. The person may open another session meanwhile, and then nothing is shown.
  async function refuse(id, number) {
    if (sending) return;
    sending = true;
    say("");
    try {
      const session = await refuseDetail(id, number);
      if (id !== shown) return;
      say(`${number} is a gap now, because nobody asked for it. Take it out under "Correct the requirements".`);
      changed(session); // calls show
      $("details-title").focus(); // the button is gone, and the focus with it
    } catch (error) {
      if (id === shown) say("", error.message);
    } finally {
      sending = false;
    }
  }

  return { show };
}
