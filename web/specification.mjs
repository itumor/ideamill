// Bringing the OpenSpec files into the repo from the page. Below a published plan a button opens
// a pull request, or updates the open one. A person merges it on GitHub.
import { issueAddress } from "./plan.mjs";
import { bringSpecification, readReadiness, readSession } from "./sessions.mjs";

// requestOf returns {number, address} of the stored pull request in the repo of the session, or null.
export function requestOf(session) {
  const repo = session?.repo ?? "";
  const [, stored] = Object.entries(session?.specifications ?? {}).find(([name]) => name.toLowerCase() === repo.toLowerCase()) ?? [];
  const address = issueAddress({ repo, number: stored?.number }).replace(/\/issues\/(\d+)$/, "/pull/$1");
  return address ? { number: stored.number, address } : null;
}

const isPublished = (session) => Boolean(session?.plan) && session.stage === "published";
const signatureOf = ({ repo, plan }) => JSON.stringify([repo, plan]);

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

// startSpecification connects the controls. changed gets the session after a call. The
// result's show draws a session, or puts it away for null.
export function startSpecification(changed) {
  const states = new Map(); // id of a session -> what the page knows about its call
  let shown = null;

  function stateOf(id) {
    if (!states.has(id)) states.set(id, { signature: "", working: false, problem: "", done: "" });
    return states.get(id);
  }

  function show(session) {
    shown = session;
    if (session) draw();
  }

  async function send() {
    const session = shown;
    const { id, repo } = session;
    const state = stateOf(id);
    if (state.working) return;
    const signature = signatureOf(session);
    Object.assign(state, { signature, working: true, problem: "", done: "" });
    draw();
    try {
      const { plan, plan_sha256: hash } = await readReadiness(id);
      if (signatureOf({ repo, plan }) !== signature) throw new Error("Look at the plan again, then press the button: it was changed meanwhile.");
      const { number, created, edited } = await bringSpecification(id, hash, repo);
      state.done = `Pull request #${number} was ${created ? "opened" : "updated"}.${edited ? " Its title and text stay as a person changed them." : ""}`;
    } catch (error) {
      state.problem = error.message;
    }
    try {
      const newer = await readSession(id); // it has the number, and what was changed elsewhere
      state.signature = signatureOf(newer);
      if (shown?.id === id) changed(newer); // calls show
    } catch (error) {
      state.problem ||= error.message;
    }
    state.working = false;
    if (shown?.id === id) draw();
  }

  function draw() {
    $("specification").hidden = !isPublished(shown);
    if (!isPublished(shown)) return;
    const state = stateOf(shown.id);
    const current = state.signature === signatureOf(shown); // what was said about another plan or repo is over
    // The button stays enabled for the focus; it does nothing while a call runs.
    if (state.working) $("specification-send").setAttribute("aria-disabled", "true");
    else $("specification-send").removeAttribute("aria-disabled");
    write("specification-working", state.working ? "Ideamill is writing the files to a branch on GitHub. This takes a few seconds." : current ? state.done : "");
    write("specification-problem", current ? state.problem : "");
    drawLink(requestOf(shown));
  }

  function drawLink(request) {
    const line = $("specification-link");
    line.hidden = !request;
    if (!request) {
      line.replaceChildren();
      return;
    }
    if (line.children[0]?.getAttribute("href") === request.address) return; // keeps the focus
    const link = document.createElement("a");
    link.textContent = `Pull request #${request.number} on GitHub`;
    link.setAttribute("href", request.address);
    link.setAttribute("target", "_blank"); // the page can hold edits that nobody saved
    link.setAttribute("rel", "noopener noreferrer");
    line.replaceChildren(link);
  }

  $("specification-send").addEventListener("click", send);

  return { show };
}
