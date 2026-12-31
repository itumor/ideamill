// Speaking instead of typing: the microphone button and the space bar. The words go into the
// message field, and from there the same way as typed ones.
import { maxMinutes, record } from "./recorder.mjs";
import { sessionID, transcribe } from "./sessions.mjs";
import { toWav } from "./wav.mjs";

const holdTime = 500; // ms; a shorter press is a tap, and the next tap stops
const sendDelay = 2000; // ms
const setting = "ideamill.voice.send"; // "off" in the storage of the browser turns the sending off

const words = {
  ready: "Tap or hold to speak",
  starting: "Waiting for the microphone",
  listening: "Listening: tap to stop",
  writing: "Writing down",
};
const news = {
  ready: "",
  starting: "Allow the microphone if the browser asks.",
  listening: `Speak now, for ${maxMinutes} minutes at most. Escape cancels the recording.`,
  writing: "Your words are being written down. Escape stops it.",
};

const $ = (id) => document.getElementById(id);
const button = $("speak");
const field = $("message");

let state = "ready";
let run = null; // the recording and its way to text: {recording, giveUp, id, edited}
let heldSince = null; // when the press began that started the recording
let spaceDown = false; // the space bar is ours until it comes up
let waiting = null; // the sending that waits: {timer, id, text}
let opening = false; // the address names a session that the page does not show yet

const openID = () => sessionID(location.hash);

function setState(next) {
  state = next;
  button.dataset.state = next;
  $("speak-words").textContent = words[next];
  if (next === "writing") button.setAttribute("aria-disabled", "true");
  else button.removeAttribute("aria-disabled");
  $("speak-level").hidden = next !== "listening";
  $("speak-level").value = 0;
  say(news[next]);
}

function say(text, problem = "") {
  $("speak-news").textContent = text;
  $("speak-problem").textContent = problem;
}

function press() {
  if (state === "listening") run.recording.stop();
  else if (state === "starting") cancel();
  else if (state === "ready" && !opening && !$("session").hidden) speak();
}

function hold() {
  const before = state;
  press();
  heldSince = before === "ready" && state === "starting" ? Date.now() : null;
}

// letGo ends a hold. Whoever lets go before the sound arrives, perhaps to allow the
// microphone, goes on as after a tap.
function letGo() {
  if (heldSince !== null && state === "listening" && Date.now() - heldSince >= holdTime) run.recording.stop();
  heldSince = null;
}

// cancel ends everything on its way. Text that is in the field stays there.
function cancel() {
  const old = run;
  run = null;
  keep();
  old?.recording.cancel();
  old?.giveUp.abort();
  setState("ready");
}

async function speak() {
  keep();
  const mine = { giveUp: new AbortController(), id: openID(), edited: false };
  run = mine;
  setState("starting");
  mine.recording = record({
    started: () => setState("listening"),
    level: (value) => { $("speak-level").value = value; },
  });
  let text;
  let problem = "";
  try {
    const sound = await mine.recording.done;
    if (run !== mine) return;
    setState("writing");
    text = await writeDown(sound, mine.giveUp.signal);
  } catch (error) {
    problem = error.message;
    if (state !== "writing") problem = microphoneProblem(error);
  }
  if (run !== mine) return; // cancelled, or another session is open
  run = null;
  setState("ready");
  if (problem) say("", problem);
  else if (mine.id === openID()) insert(text, mine.edited);
}

async function writeDown({ samples, sampleRate }, signal) {
  if (samples.length === 0) return "";
  try {
    return (await transcribe(toWav(samples, sampleRate), signal)).text.trim();
  } catch (cause) {
    throw new Error(`Your words were not written down, but you can still type. ${cause.message}`, { cause });
  }
}

function microphoneProblem({ name }) {
  if (!navigator.mediaDevices) {
    return "Open Ideamill at localhost to speak: the browser gives no microphone to this address. You can still type.";
  }
  switch (name) {
    case "NotAllowedError":
    case "SecurityError":
      return "Allow the microphone for this page in the browser and try again: it is forbidden. You can still type.";
    case "NotFoundError":
      return "Connect a microphone and try again: none was found. You can still type.";
    case "NotReadableError":
      return "Close other programs that use the microphone and try again: it does not start. You can still type.";
  }
  return "Load the page again and try once more: the recording failed. You can still type.";
}

// insert puts the words behind what the field holds already.
function insert(text, edited) {
  if (text === "") {
    say("Nothing was heard. Try again closer to the microphone.");
    return;
  }
  const draft = field.value;
  field.value = draft === "" || /\s$/.test(draft) ? draft + text : `${draft} ${text}`;
  // Who typed while speaking may not be done with it.
  if (edited || !$("speak-send").checked) {
    say("Your words are in the field. Press Send when they are right.");
    return;
  }
  say("Your words are sent in 2 seconds. Change them or press Escape to keep them here.");
  waiting = { timer: setTimeout(send, sendDelay), id: openID(), text: field.value };
}

function send() {
  const { id, text } = waiting;
  waiting = null;
  // The buttons of the interview write into the field too.
  if (id !== openID() || field.value !== text) say("");
  else if ($("send").getAttribute("aria-disabled") === "true") {
    say("Ideamill is still working on an answer. Your words are in the field: press Send afterwards.");
  } else {
    say("");
    $("message-form").requestSubmit();
  }
}

// keep stops the sending that waits, and tells whether there was one.
function keep() {
  if (!waiting) return false;
  clearTimeout(waiting.timer);
  waiting = null;
  return true;
}

function keepAndSay() {
  if (keep()) say("Your words stay in the field. Press Send when they are right.");
}

// usesSpace tells whether the space bar has a meaning of its own at element.
function usesSpace(element) {
  return element !== button && Boolean(element?.isContentEditable || ["INPUT", "TEXTAREA", "SELECT", "BUTTON"].includes(element?.tagName));
}

button.addEventListener("pointerdown", (event) => {
  if (event.button !== 0) return;
  button.setPointerCapture(event.pointerId); // the finger may slip off
  hold();
});
button.addEventListener("pointerup", letGo);
button.addEventListener("pointercancel", letGo);
button.addEventListener("contextmenu", (event) => event.preventDefault()); // a long touch opens it
// A click of a pointer has a detail and was handled above. The Enter key and screen readers have none.
button.addEventListener("click", (event) => {
  if (event.detail === 0) press();
});

document.addEventListener("keydown", (event) => {
  if (event.key === "Escape") {
    if (run) cancel();
    else keepAndSay();
  } else if (event.key === "Enter" && event.repeat && document.activeElement === button) {
    event.preventDefault(); // a held key would start and stop all the time
  } else if (event.key === " " && spaceDown) {
    event.preventDefault(); // the key repeats while it is held
  } else if (event.key === " " && !event.repeat && !event.ctrlKey && !event.altKey && !event.metaKey && !event.shiftKey) {
    if (usesSpace(document.activeElement) || $("session").hidden) return;
    event.preventDefault(); // no scrolling
    spaceDown = true;
    hold();
  }
});
document.addEventListener("keyup", (event) => {
  if (event.key !== " " || !spaceDown) return;
  event.preventDefault(); // no click on the button that has the focus
  spaceDown = false;
  letGo();
});
// The key or finger comes up elsewhere.
window.addEventListener("blur", () => {
  spaceDown = false;
  letGo();
});

field.addEventListener("input", () => {
  if (run) run.edited = true;
  keepAndSay();
});
$("message-form").addEventListener("submit", () => {
  if (keep()) say("");
});

try {
  $("speak-send").checked = localStorage.getItem(setting) !== "off";
} catch {
  // A browser without storage keeps the setting until the page closes.
}
$("speak-send").addEventListener("change", () => {
  if (!$("speak-send").checked) keepAndSay();
  try {
    localStorage.setItem(setting, $("speak-send").checked ? "on" : "off");
  } catch {
    // As above.
  }
});

// What was said belongs to the session in which it was said. The old session stays in the page
// until the new one is loaded, and a recording may not begin in between. app.mjs writes the
// title or hides the session when it is done.
window.addEventListener("hashchange", () => {
  opening = true;
  cancel();
});
const opened = new MutationObserver(() => { opening = false; });
opened.observe($("session-title"), { childList: true });
opened.observe($("session"), { attributes: true, attributeFilter: ["hidden"] });

setState("ready");
