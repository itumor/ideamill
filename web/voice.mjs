// Speaking instead of typing: the microphone button and the space bar. The words go into the
// message field, and from there the same way as typed ones. In a conversation Ideamill also
// reads its answers aloud and opens the microphone by itself. A second button does the same for
// an instruction about the plan, and a third one for feedback about the result. Their words are never
// sent by themselves and are no part of a conversation.
import { inPieces, meaningOf, startConversation, textToRead, watchSilence } from "./conversation.mjs";
import { fieldChanged, onAnswer } from "./interview.mjs";
import { maxMinutes, record } from "./recorder.mjs";
import { sessionID, transcribe } from "./sessions.mjs";
import { missingSpeech, showHint } from "./speech.mjs";
import { toWav } from "./wav.mjs";

const holdTime = 500; // ms; a shorter press is a tap, and the next tap stops
const sendDelay = 2000; // ms
const setting = "ideamill.voice.send"; // "off" in the storage of the browser turns the sending off
const conversationSetting = "ideamill.voice.conversation"; // "on" there turns the conversation on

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
const nothing = "Nothing was heard. Try again closer to the microphone.";

const $ = (id) => document.getElementById(id);
const placeOf = (name, field) => ({
  button: $(name), words: $(`${name}-words`), level: $(`${name}-level`), news: $(`${name}-news`), problem: $(`${name}-problem`), field: $(field),
  hint: $(`${name}-hint`), kept: $(`${name}-kept`), again: $(`${name}-again`), discard: $(`${name}-discard`),
});
const message = placeOf("speak", "message");
// What the person presses when the words in the field are right.
const instruction = { ...placeOf("instruct-speak", "instruct"), send: "Show the changes" };
const feedback = { ...placeOf("feedback-speak", "feedback-text"), send: "Send what I think" };
const places = [message, instruction, feedback];
const { button, field } = message;

let state = "ready";
let place = message; // where the words of the newest recording go; there is one at a time
let run = null; // the recording and its way to text: {recording, giveUp, id, at, wav, edited, questions, byHand, heard}
let kept = null; // the run whose recording was not written down; it stays in memory only, and there is one at a time
let heldSince = null; // when the press began that started the recording
let spaceDown = false; // the space bar is ours until it comes up
let waiting = null; // the sending that waits: {timer, id, text}
let opening = false; // the address names a session that the page does not show yet
let latest = null; // the newest answer of the open session, from interview.mjs
let reading = null; // the utterances of the voice; some browsers forget those that nobody holds

const openID = () => sessionID(location.hash);
const synth = window.speechSynthesis; // missing in some browsers, and the conversation with it
const conversation = startConversation({
  read,
  hush,
  open: () => { if (!run) speak(); },
  close: cancel,
});

function setState(next) {
  state = next;
  place.button.dataset.state = next;
  place.words.textContent = words[next];
  if (next === "writing") place.button.setAttribute("aria-disabled", "true");
  else place.button.removeAttribute("aria-disabled");
  place.level.hidden = next !== "listening";
  place.level.value = 0;
  say(news[next], "", place);
  showKept();
}

// showKept shows the buttons for the kept recording in its session, while nothing else is on its way.
function showKept() {
  for (const at of places) at.kept.hidden = !(kept?.at === at && kept.id === openID() && state === "ready" && !opening);
}

function clearHints() {
  for (const at of places) at.hint.replaceChildren();
}

function say(text, problem = "", at = message) {
  at.news.textContent = text;
  at.problem.textContent = problem;
}

// isApart tells whether the recording is for a field outside of the interview.
const isApart = () => run !== null && place !== message;

function press(at) {
  if (state !== "ready" && at !== place) say("Finish the other recording first, or press Escape to cancel it.", "", at);
  else if (state === "listening") stopByHand();
  else if (state === "starting") cancel();
  else if (state === "ready" && !opening && !$("session").hidden) {
    if (at !== message) {
      conversation.tell("leave"); // Ideamill may be reading aloud
      keepAndSay();
      speak(at);
    } else if (conversation.state() === "off") speak();
    else conversation.tell("talk");
  }
}

function stopByHand() {
  run.byHand = true;
  run.recording.stop();
}

function hold(at) {
  const before = state;
  press(at);
  heldSince = before === "ready" && state === "starting" ? Date.now() : null;
}

// letGo ends a hold. Whoever lets go before the sound arrives, perhaps to allow the
// microphone, goes on as after a tap.
function letGo() {
  if (heldSince !== null && state === "listening" && Date.now() - heldSince >= holdTime) stopByHand();
  heldSince = null;
}

// cancel ends everything on its way. Text that is in the field stays there.
function cancel() {
  const old = run;
  run = null;
  keep();
  old?.recording?.cancel(); // it is missing while the page asks for the speech server
  old?.giveUp.abort();
  setState("ready");
  conversation.tell("leave");
}

// read says an answer and its questions. The microphone opens after the last piece.
function read(answer) {
  const { text, lang } = textToRead(answer);
  // A voice on this machine is better: the others send the text to their maker.
  const voice = synth.getVoices().find((v) => v.localService && v.lang.toLowerCase().split(/[-_]/)[0] === lang);
  const mine = inPieces(text).map((piece) => {
    const utterance = new SpeechSynthesisUtterance(piece);
    utterance.lang = voice?.lang ?? lang;
    if (voice) utterance.voice = voice;
    return utterance;
  });
  if (mine.length === 0) {
    conversation.tell("spoken");
    return;
  }
  reading = mine;
  say("Ideamill reads aloud. A key stops it. Tap the microphone or press the space bar to answer at once.");
  for (const utterance of mine) {
    utterance.onerror = () => {
      if (reading !== mine) return; // stopped on purpose
      conversation.tell("leave");
      say("", "Press a button of the page once and try again: the browser did not read aloud. The answer is in the page.");
    };
  }
  mine.at(-1).onend = () => {
    if (reading === mine) conversation.tell("spoken");
  };
  for (const utterance of mine) synth.speak(utterance);
}

function hush() {
  reading = null;
  synth.cancel();
  say("");
}

async function speak(at = message) {
  const waited = keep();
  place = at;
  const mine = { giveUp: new AbortController(), id: openID(), at, wav: null, edited: false, questions: latest?.questions ?? [], byHand: false };
  const silence = watchSilence();
  mine.heard = silence.heard;
  run = mine;
  clearHints();
  setState("starting");
  const missing = await missingSpeech();
  if (run !== mine) return;
  if (missing) {
    run = null;
    setState("ready");
    conversation.tell("leave");
    if (waited) say("Your words stay in the field. Press Send when they are right.");
    showHint(at.hint, missing);
    return;
  }
  mine.recording = record({
    started: () => {
      kept = null; // the new recording takes its place
      setState("listening");
    },
    level: (value) => {
      at.level.value = value;
      // Whoever holds the button ends the recording by letting go.
      if (silence.ended(value, Date.now()) && conversation.state() === "listening" && heldSince === null) mine.recording.stop();
    },
  });
  let sound;
  try {
    sound = await mine.recording.done;
  } catch (error) {
    if (run !== mine) return;
    run = null;
    setState("ready");
    conversation.tell("leave");
    say("", microphoneProblem(error), at);
    return;
  }
  if (run !== mine) return;
  if (conversation.state() === "listening" && !silence.heard() && !mine.byHand) {
    // Nobody spoke until the time limit. A model may find words even in silence.
    cancel();
    say(nothing);
    return;
  }
  if (sound.samples.length > 0) mine.wav = toWav(sound.samples, sound.sampleRate);
  await writeDown(mine);
}

// writeDown brings the recording of mine to its field. If that fails, the recording is kept.
async function writeDown(mine) {
  const { at } = mine;
  setState("writing");
  conversation.tell("heard");
  let text = "";
  let problem = "";
  try {
    if (mine.wav) text = (await transcribe(mine.wav, mine.giveUp.signal)).text.trim();
  } catch (error) {
    problem = `Your words were not written down, but you can still type. ${error.message}`;
  }
  if (run !== mine) return; // cancelled, or another session is open
  run = null;
  kept = problem ? mine : null;
  setState("ready");
  if (problem) {
    conversation.tell("leave");
    say("", problem, at);
  } else if (mine.id !== openID()) conversation.tell("leave");
  else if (conversation.state() === "writing") reply(text, mine);
  else insert(text, mine.edited, at);
}

// writeAgain sends the kept recording once more. It stays kept until its words are there, also after Escape.
async function writeAgain(at) {
  if (at.kept.hidden) return;
  conversation.tell("leave"); // Ideamill may be reading aloud
  keep();
  clearHints();
  place = at;
  run = { ...kept, giveUp: new AbortController(), recording: null, byHand: true, heard: () => true };
  at.button.focus(); // the pressed button goes away
  await writeDown(run);
}

function discard(at) {
  if (at.kept.hidden) return;
  kept = null;
  at.button.focus(); // as above
  showKept();
  say("The recording is discarded.", "", at);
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

// reply sends what was said in a conversation at once: the silence was the waiting.
function reply(text, { questions, edited, byHand }) {
  if (text === "") {
    say(nothing);
    conversation.tell(byHand ? "leave" : "nothing"); // a noise does not end the conversation
    return;
  }
  conversation.tell("done");
  const draft = field.value.trimEnd();
  field.value = (draft === "" ? "" : draft + "\n") + meaningOf(text, questions);
  fieldChanged();
  if (edited) {
    say("Your words are in the field. Press Send when they are right.");
    return;
  }
  waiting = { timer: null, id: openID(), text: field.value };
  send();
}

// insert puts the words behind what the field holds already.
function insert(text, edited, at) {
  if (text === "") {
    say(nothing, "", at);
    return;
  }
  const draft = at.field.value;
  at.field.value = draft === "" || /\s$/.test(draft) ? draft + text : `${draft} ${text}`;
  if (at === message) fieldChanged();
  else {
    say(`Your words are in the field. Press ${at.send} when they are right.`, "", at);
    return;
  }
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
    say("Ideamill is still working for this idea. Your words are in the field: press Send afterwards.");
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

for (const at of places) {
  at.button.addEventListener("pointerdown", (event) => {
    if (event.button !== 0) return;
    at.button.setPointerCapture(event.pointerId); // the finger may slip off
    hold(at);
  });
  at.button.addEventListener("pointerup", letGo);
  at.button.addEventListener("pointercancel", letGo);
  at.button.addEventListener("contextmenu", (event) => event.preventDefault()); // a long touch opens it
  // A click of a pointer has a detail and was handled above. The Enter key and screen readers have none.
  at.button.addEventListener("click", (event) => {
    if (event.detail === 0) press(at);
  });
  at.again.addEventListener("click", () => writeAgain(at));
  at.discard.addEventListener("click", () => discard(at));
}

document.addEventListener("keydown", (event) => {
  if (!event.repeat) conversation.tell("key");
  if (event.key === "Escape") {
    if (run) cancel();
    else keepAndSay();
  } else if (event.key === "Enter" && event.repeat && places.some((at) => at.button === document.activeElement)) {
    event.preventDefault(); // a held key would start and stop all the time
  } else if (event.key === " " && spaceDown) {
    event.preventDefault(); // the key repeats while it is held
  } else if (event.key === " " && !event.repeat && !event.ctrlKey && !event.altKey && !event.metaKey && !event.shiftKey) {
    if (usesSpace(document.activeElement) || $("session").hidden) return;
    event.preventDefault(); // no scrolling
    spaceDown = true;
    hold(message);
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
  if (kept) kept.edited = true; // its words are not sent by themselves any more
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

// setConversation follows the switch.
function setConversation(on) {
  $("conversation-on").checked = on;
  $("conversation-stop").hidden = !on;
  if (!on) {
    conversation.tell("off");
    return;
  }
  conversation.tell("on");
  if (isApart()) return;
  // A recording that runs already belongs to the conversation now.
  if (run) conversation.tell("talk");
  if (state === "writing") conversation.tell("heard");
}

function chooseConversation(on) {
  setConversation(on);
  try {
    localStorage.setItem(conversationSetting, on ? "on" : "off");
  } catch {
    // As above.
  }
}

if (synth) {
  $("conversation").hidden = false;
  synth.getVoices(); // some browsers load the list only after the first question
  let on = false;
  try {
    on = localStorage.getItem(conversationSetting) === "on";
  } catch {
    // As above.
  }
  setConversation(on);
  $("conversation-on").addEventListener("change", () => {
    const { checked } = $("conversation-on");
    chooseConversation(checked);
    // Start with what the person is asked now. Without an answer they begin.
    if (checked && !opening && !isApart() && latest?.id === openID() && latest.text) conversation.tell("answer", latest);
  });
  $("conversation-stop").addEventListener("click", () => {
    $("conversation-on").focus(); // the button goes away
    chooseConversation(false);
  });
  window.addEventListener("pagehide", () => synth.cancel()); // some browsers read on
}
onAnswer((answer) => {
  latest = answer;
  if (!answer?.fresh || answer.id !== openID()) return;
  if (isApart()) return; // nothing is read into the recording
  // Who used a button instead of speaking hears the answer too, with the microphone closed.
  if (conversation.state() === "listening" && !run?.heard()) cancel();
  conversation.tell("answer", answer);
});

// What was said belongs to the session in which it was said. The old session stays in the page
// until the new one is loaded, and a recording may not begin in between. app.mjs writes the
// title or hides the session when it is done.
window.addEventListener("hashchange", () => {
  opening = true;
  clearHints();
  cancel();
});
const opened = new MutationObserver(() => {
  opening = false;
  showKept();
});
opened.observe($("session-title"), { childList: true });
opened.observe($("session"), { attributes: true, attributeFilter: ["hidden"] });

setState("ready");
