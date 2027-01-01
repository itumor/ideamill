// Says before a recording whether speaking can work, for every page with a microphone button.
import { readHealth, readSpeech } from "./sessions.mjs";

const patience = 2000; // ms; the server itself waits a second for the speech server

const sentence = "No speech server runs, so nothing was recorded. You can still type.";

// missingSpeech returns null if a recording may start, and otherwise what showHint shows: {command, model, hint}.
// It asks anew each time, so that a server that was started meanwhile counts. Only a clear no of Ideamill stops a
// recording: when health cannot be read, or not in time, the person may speak.
export async function missingSpeech() {
  try {
    if ((await inTime(readHealth))?.speech !== false) return null;
  } catch {
    return null;
  }
  try {
    return (await inTime(readSpeech)) ?? {};
  } catch {
    return {}; // the sentence alone is true too
  }
}

// showHint writes into element that no speech server runs, and how to start one.
export function showHint(element, { command, model, hint }) {
  const parts = [line("p", sentence)];
  if (hint) parts.push(line("p", hint));
  if (command) parts.push(line("code", command));
  if (model) parts.push(line("p", `Get the file of the model at ${model}`));
  element.replaceChildren(...parts);
}

function line(tag, text) {
  const element = document.createElement(tag);
  element.textContent = text;
  return element;
}

// inTime fails if ask, which gets a signal to give up, has no answer soon.
async function inTime(ask) {
  const giveUp = new AbortController();
  let timer;
  const late = new Promise((_, reject) => {
    timer = setTimeout(() => {
      reject(new Error("There was no answer in time."));
      giveUp.abort();
    }, patience);
  });
  try {
    return await Promise.race([ask(giveUp.signal), late]);
  } finally {
    clearTimeout(timer);
  }
}
