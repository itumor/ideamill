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
// sendNotes does the same with a File, or with pasted text and no name. The server reads the
// bytes as they are, because only it knows how to decode them.
export const sendNotes = (id, name, content) =>
  request("POST", `${path(id)}/notes${name ? `?${new URLSearchParams({ name })}` : ""}`, { headers: { "Content-Type": "text/plain" }, body: content });

const path = (id) => `api/sessions/${encodeURIComponent(id)}`;

// The program serves the page as "/" and redirects "/index.html" to it. A page with that name
// comes from another file server, or from the disk, and has no calls behind it.
const isBareFile = () => location.pathname.endsWith("/index.html");

// call sends body as JSON.
function call(method, url, body) {
  if (body === undefined) return request(method, url);
  return request(method, url, { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

// request returns the answer. The message of its error is a sentence for the person.
async function request(method, url, more = {}) {
  if (isBareFile()) throw new Error("Start Ideamill and open the address that it prints: this page is only a file.");
  let response;
  try {
    response = await fetch(url, { method, ...more });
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
