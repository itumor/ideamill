// Speaking in the chat "Quick start": the microphone button, the switch "Send at once", and reading aloud how a run
// ended. The words go into the field and from there the same way as typed ones, so nothing that is said approves or
// publishes a plan. voice.mjs does the same for the page of a session. Before open is called nothing is asked here.
import { maxMinutes, record } from "./recorder.mjs";
import { transcribe } from "./sessions.mjs";
import { microphoneProblem, missingSpeech, showHint, utterancesOf } from "./speech.mjs";
import { toWav } from "./wav.mjs";

const holdTime = 500; // ms; a shorter press is a tap, and the next tap stops
const sendSetting = "ideamill.quick.send"; // "on" in the storage of the browser turns the sending on
const readSetting = "ideamill.quick.read"; // "on" there turns the reading on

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
const inField = "Your words are in the field. Press Send when they are right.";

const $ = (id) => document.getElementById(id);

// clock writes seconds as 1:05.
const clock = (seconds) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;

// startQuickVoice returns the part for quickpage.mjs. chat returns the id of the open chat, changed is called after words
// came into the field, and send sends the field, if canSend says that this is possible now.
export function startQuickVoice({ chat, changed, canSend, send }) {
  const button = $("quick-mic");
  const field = $("quick-text");
  const synth = window.speechSynthesis; // missing in some browsers, and the reading with it

  let state = "ready";
  let off = ""; // why speaking cannot work now and what to do, or "" if it can
  let run = null; // the recording and its way to text: {recording, giveUp, wav, edited}
  let kept = null; // {wav, edited, chat} of a recording that was not written down; it stays in memory only
  let heldSince = null; // when the press began that started the recording
  let keyDown = false; // the space bar holds the button
  let looks = 0; // counts looks, so that a late answer does not win
  let timer;
  let reading = null; // the utterances of the voice; some browsers forget those that nobody holds

  function setState(next, why = "") {
    state = next;
    off = why;
    button.dataset.state = off ? "off" : next;
    $("quick-mic-words").textContent = off ? `Speaking is off. ${off}` : words[next];
    if (off || next === "writing") button.setAttribute("aria-disabled", "true");
    else button.removeAttribute("aria-disabled");
    clearTimeout(timer);
    $("quick-listen").hidden = next !== "listening";
    $("quick-level").value = 0;
    if (next === "listening") showTime(Date.now());
    $("quick-mic-off").textContent = "";
    say(news[next]);
    showKept();
  }

  // showTime is no status, because a screen reader would speak into the recording every second.
  function showTime(since) {
    $("quick-time").textContent = `Listening ${clock(Math.floor((Date.now() - since) / 1000))} of ${clock(maxMinutes * 60)}`;
    timer = setTimeout(() => showTime(since), 1000);
  }

  function showKept() {
    $("quick-mic-kept").hidden = !(kept && kept.chat === chat() && state === "ready");
  }

  function say(text, problem = "") {
    $("quick-mic-news").textContent = text;
    $("quick-mic-problem").textContent = problem;
  }

  const clearHint = () => $("quick-mic-hint").replaceChildren();

  // whatToDo turns the answer of missingSpeech into the name of the button. Without a command, as in the demo, starting
  // a server does not help, and the hint says so.
  const whatToDo = ({ command, hint }) =>
    hint && !command ? hint : "Start the speech server and press this button again: it shows how. You can still type.";

  // look finds out whether speaking can work, without asking for the microphone.
  async function look() {
    const mine = ++looks;
    if (state !== "ready") return;
    let why = "";
    if (!navigator.mediaDevices) why = microphoneProblem({});
    else if (await isForbidden()) why = microphoneProblem({ name: "NotAllowedError" });
    else {
      const missing = await missingSpeech();
      if (missing) why = whatToDo(missing);
    }
    if (mine !== looks || state !== "ready" || (!why && !off)) return;
    clearHint();
    setState("ready", why);
    $("quick-mic-off").textContent = why && `Speaking is off. ${why}`;
  }

  function press() {
    if (state === "listening") run.recording.stop();
    else if (state === "starting") cancel();
    else if (state === "ready") speak();
  }

  function hold() {
    const before = state;
    press();
    heldSince = before === "ready" && state === "starting" ? Date.now() : null;
  }

  // letGo ends a hold. Whoever lets go before the sound arrives, perhaps to allow the microphone, goes on as after a tap.
  function letGo() {
    if (heldSince !== null && state === "listening" && Date.now() - heldSince >= holdTime) run.recording.stop();
    heldSince = null;
  }

  // cancel ends the recording or the writing down. Text that is in the field stays there.
  function cancel() {
    const old = run;
    if (!old) return;
    run = null;
    old.recording?.cancel(); // it is missing while the page asks for the speech server
    old.giveUp.abort();
    setState("ready");
  }

  async function speak() {
    hush();
    clearHint();
    looks++;
    const mine = { recording: null, giveUp: new AbortController(), wav: null, edited: false };
    run = mine;
    setState("starting");
    const missing = navigator.mediaDevices ? await missingSpeech() : null;
    if (run !== mine) return;
    if (missing) {
      run = null;
      setState("ready", whatToDo(missing));
      showHint($("quick-mic-hint"), missing);
      return;
    }
    mine.recording = record({
      started: () => {
        kept = null; // the new recording takes its place
        setState("listening");
      },
      level: (value) => { $("quick-level").value = value; },
    });
    let sound;
    try {
      sound = await mine.recording.done;
    } catch (error) {
      if (run !== mine) return;
      run = null;
      const problem = microphoneProblem(error);
      setState("ready", problem);
      say("", problem);
      return;
    }
    if (run !== mine) return;
    if (sound.samples.length > 0) mine.wav = toWav(sound.samples, sound.sampleRate);
    await writeDown(mine);
  }

  // writeDown brings the recording of mine to the field. If that fails, the recording is kept.
  async function writeDown(mine) {
    setState("writing");
    let text = "";
    let problem = "";
    try {
      if (mine.wav) text = (await transcribe(mine.wav, mine.giveUp.signal)).text.trim();
    } catch (error) {
      problem = `Your words were not written down, but you can still type. ${error.message}`;
    }
    if (run !== mine) return; // cancelled, or another chat is open
    run = null;
    kept = problem ? { wav: mine.wav, edited: mine.edited, chat: chat() } : null;
    setState("ready");
    if (problem) say("", problem);
    else insert(text, mine.edited);
  }

  // writeAgain sends the kept recording once more. It stays kept until its words are there, also after Escape.
  function writeAgain() {
    hush();
    clearHint();
    looks++;
    run = { recording: null, giveUp: new AbortController(), wav: kept.wav, edited: kept.edited };
    button.focus(); // the pressed button goes away
    writeDown(run);
  }

  function discard() {
    kept = null;
    button.focus(); // as above
    showKept();
    say("The recording is discarded.");
  }

  // insert puts the words behind what the field holds already.
  function insert(text, edited) {
    if (text === "") {
      say("Nothing was heard. Try again closer to the microphone.");
      return;
    }
    const draft = field.value;
    field.value = draft === "" || /\s$/.test(draft) ? draft + text : `${draft} ${text}`;
    changed();
    // Who typed while speaking may not be done with it.
    if (edited || !$("quick-mic-send").checked) say(inField);
    else if (!canSend()) say("Ideamill is still working. Your words are in the field: press Send afterwards.");
    else send();
  }

  // read says how a run ended, if the person wants that. Nothing is read into a recording.
  function read(text) {
    if (!synth || !$("quick-read").checked || !text || state === "starting" || state === "listening") return;
    hush();
    const mine = utterancesOf({ text }, synth);
    if (mine.length === 0) return;
    reading = mine;
    $("quick-hush").hidden = false;
    for (const utterance of mine) {
      utterance.onerror = () => {
        if (reading !== mine) return; // stopped on purpose
        hush();
        say("", "Press a button of the page once, and the next answer can be read: the browser did not read aloud. The answer is in the chat.");
      };
    }
    mine.at(-1).onend = () => { if (reading === mine) hush(); };
    for (const utterance of mine) synth.speak(utterance);
  }

  function hush() {
    if (!reading) return;
    reading = null;
    synth.cancel();
    const stop = $("quick-hush");
    const focused = document.activeElement === stop;
    stop.hidden = true;
    if (focused) field.focus(); // a hidden button loses the focus
  }

  // remember connects a switch with its place in the storage of the browser.
  function remember(id, setting) {
    const input = $(id);
    input.checked = false;
    try {
      input.checked = localStorage.getItem(setting) === "on";
    } catch {
      // A browser without storage keeps the setting until the page closes.
    }
    input.addEventListener("change", () => {
      try {
        localStorage.setItem(setting, input.checked ? "on" : "off");
      } catch {
        // As above.
      }
    });
  }

  remember("quick-mic-send", sendSetting);
  remember("quick-read", readSetting);
  $("quick-read").addEventListener("change", () => { if (!$("quick-read").checked) hush(); });
  $("quick-read-choice").hidden = !synth;
  $("quick-hush").addEventListener("click", hush);
  $("quick-mic-again").addEventListener("click", writeAgain);
  $("quick-mic-discard").addEventListener("click", discard);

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
  button.addEventListener("keydown", (event) => {
    if (event.key === "Enter" && event.repeat) event.preventDefault(); // a held key would start and stop all the time
    if (event.key !== " ") return;
    event.preventDefault(); // no click: the key holds the button like a finger
    if (event.repeat || keyDown) return;
    keyDown = true;
    hold();
  });
  button.addEventListener("keyup", (event) => {
    if (event.key !== " ") return;
    event.preventDefault();
    keyDown = false;
    letGo();
  });
  // The key or finger comes up elsewhere.
  window.addEventListener("blur", () => {
    keyDown = false;
    letGo();
  });
  window.addEventListener("pagehide", hush); // some browsers read on
  document.addEventListener?.("keydown", (event) => {
    if (event.key !== "Escape") return;
    cancel();
    hush();
  });
  field.addEventListener("input", () => {
    if (run) run.edited = true;
    if (kept?.chat === chat()) kept.edited = true; // its words are not sent by themselves any more
  });

  setState("ready");

  return {
    // open is called when a chat is shown, also when it is the same as before.
    open() {
      showKept();
      synth?.getVoices(); // some browsers load the list only after the first question
      look();
    },
    // close ends recording and reading, because the person leaves the chat.
    close() {
      looks++;
      heldSince = null;
      cancel();
      hush();
      clearHint();
      say("");
    },
    read,
    hush,
  };
}

// isForbidden tells whether the browser refuses the microphone without asking. Not every browser can say that.
async function isForbidden() {
  try {
    return (await navigator.permissions.query({ name: "microphone" })).state === "denied";
  } catch {
    return false;
  }
}
