// What every page with a microphone button needs: whether speaking can work, why the microphone does not, and the pieces
// that the voice of the browser reads aloud.
import { inPieces, textToRead } from "./conversation.mjs";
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

// microphoneProblem says what to do about the error of a recording.
export function microphoneProblem({ name }) {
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

// utterancesOf returns what synth has to speak, one after the other, to read an answer {text, questions} aloud.
export function utterancesOf(answer, synth) {
  const { text, lang } = textToRead(answer);
  // A voice on this machine is better: the others send the text to their maker.
  const voice = synth.getVoices().find((v) => v.localService && v.lang.toLowerCase().split(/[-_]/)[0] === lang);
  return inPieces(text).map((piece) => {
    const utterance = new SpeechSynthesisUtterance(piece);
    utterance.lang = voice?.lang ?? lang;
    if (voice) utterance.voice = voice;
    return utterance;
  });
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
