// The calls of the page and the address of a session. Nothing here touches the page.

// sessionID returns the id in a hash such as "#/s/0123456789abcdef", or null.
// The server decides whether the id is a good one.
export function sessionID(hash) {
  return /^#\/s\/(.+)$/.exec(hash)?.[1] ?? null;
}

export const sessionHash = (id) => `#/s/${id}`;

// active leaves out what is archived and keeps the order of the server, the newest first.
export const active = (sessions) => sessions.filter((s) => !s.archived);

export const listSessions = () => call("GET", "api/sessions");
export const createSession = (title) => call("POST", "api/sessions", { title });
export const readSession = (id) => call("GET", path(id));
export const readHealth = () => call("GET", "api/health");
export const changeSession = (id, change) => call("PATCH", path(id), change);
// sendMessage runs one round of the interview, which can take minutes, and returns the session.
export const sendMessage = (id, text) => call("POST", `${path(id)}/messages`, { text });

// transcribe returns {text} for the bytes of a WAV file, which can take minutes. signal gives up.
export function transcribe(wav, signal) {
  const form = new FormData();
  form.append("file", new Blob([wav], { type: "audio/wav" }), "recording.wav");
  return call("POST", "api/transcribe", form, signal);
}

const path = (id) => `api/sessions/${encodeURIComponent(id)}`;

// The program serves the page as "/" and redirects "/index.html" to it. A page with that name
// comes from another file server, or from the disk, and has no calls behind it.
const isBareFile = () => location.pathname.endsWith("/index.html");

// call returns the answer. The message of its error is a sentence for the person.
async function call(method, url, body, signal) {
  if (isBareFile()) throw new Error("Start Ideamill and open the address that it prints: this page is only a file.");
  const options = { method };
  if (signal) options.signal = signal;
  if (body instanceof FormData) {
    options.body = body; // the browser writes the header, which names the border of the parts
  } else if (body !== undefined) {
    options.headers = { "Content-Type": "application/json" };
    options.body = JSON.stringify(body);
  }
  let response;
  try {
    response = await fetch(url, options);
  } catch (cause) {
    throw new Error("Check that Ideamill is running: it does not answer.", { cause });
  }
  let answer;
  try {
    answer = await response.json();
  } catch (cause) {
    throw new Error("Load the page again: the answer of Ideamill cannot be read.", { cause });
  }
  if (!response.ok) throw new Error(answer?.error ?? `Try again: Ideamill answered with status ${response.status}.`);
  return answer;
}
