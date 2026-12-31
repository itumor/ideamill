// The repo that the idea is about: the field for its name, what the server read there, and the
// facts that the interview took from it.
import { isOnGitHub, trackerOf } from "./plan.mjs";
import { changeSession, readRepo } from "./sessions.mjs";

// repoIn takes the address of a repo too, because that is what people copy. The address of a project on GitLab
// becomes host/group/project, also from one of its pages, and that of a project in Jira jira:host/KEY. Only
// atlassian.net is surely Jira; every other address needs jira: in front. The server checks the name.
export function repoIn(text) {
  const jira = jiraIn(text.trim());
  if (jira) return jira;
  const name = text.trim().replace(/^(https?:\/\/)?(www\.)?github\.com\//i, "");
  const address = /^https?:\/\/([^/]+)(\/[^?#]*)/i.exec(name);
  const plain = address ? address[1].toLowerCase() + address[2] : name;
  return plain.replace(/(\/[^/]+\/[^/]+)\/-(\/.*)?$/, "$1").replace(/(\.git)?\/*$/, "");
}

function jiraIn(text) {
  const [, prefix, scheme, host, path] = /^(jira:)?(https?:\/\/)?([^/\s?#]+)(\/[^?#]*)/i.exec(text) ?? [];
  if (!host || !(prefix ? scheme || !/^\d{1,5}$/.test(host) : /(^|\.)atlassian\.net$/i.test(host))) return "";
  // The pages /browse/KEY-12, /projects/KEY and /jira/software/c/projects/KEY/boards/1 name the key.
  const page = /^(.*?)(?:\/browse|(?:\/jira\/[^/]+(?:\/c)?)?\/projects)\/([a-z][a-z0-9_]+)(?:-\d+)?(?:\/.*)?$/i.exec(path);
  const [, below, key] = page ?? /^(.*)\/([a-z][a-z0-9_]+)\/*$/i.exec(path) ?? [];
  return key ? `jira:${host.toLowerCase()}${below}/${key.toUpperCase()}` : "";
}

const count = (n, one, more) => `${n} ${n === 1 ? one : more}`;

// whatWasRead returns the parts to show for a session. A part has a text or items.
export function whatWasRead({ repo, repos }) {
  if (!repo) return [];
  if (!isOnGitHub(repo)) return [{ title: `The project is ${repo}`, text: `Ideamill publishes to this project on ${trackerOf(repo)}. It does not read its files or issues for the interview.` }];
  const content = repos?.[repo];
  if (!content) return [{ title: `What was read of ${repo}`, text: "Nothing yet: press “Read the repo”." }];
  const { files, names, languages, open_issues: open, more_issues: more, left_out: leftOut, facts } = content;
  const items = files.map(({ path, cut }) => (cut ? `${path} (only the beginning)` : path));
  if (names.length) items.push(count(names.length, "name of a file", "names of files"));
  if (languages.length) items.push(`Languages: ${languages.join(", ")}`);
  items.push(`Open issues: ${more ? "at least " : ""}${open}`);
  if (leftOut) items.push("Something was left out, because Ideamill reads at most 200 KB of a repo.");
  const read = { title: `What was read of ${repo}`, items };
  // Files can be there and still be left out, so only a complete list tells that there is nothing.
  if (!files.length && !names.length && !leftOut) read.text = "There is nothing to read in this repo yet. The interview goes on without it.";
  const parts = [read];
  if (facts?.length) parts.push({ title: "Facts from the repo", items: facts.map(({ what, file }) => `${what} (${file})`) });
  return parts;
}

const $ = (id) => document.getElementById(id);

function make(tag, text, className) {
  const element = document.createElement(tag);
  element.textContent = text;
  if (className) element.className = className;
  return element;
}

// startRepo connects the form. changed gets the session after its repo was read, while that
// session is open. The result's show draws a session, or puts it away for null.
export function startRepo(changed) {
  const states = new Map(); // id of a session -> {typed, working, problem}
  let shown = null;

  function stateOf(id) {
    // typed is null while the field shows the repo of the session
    if (!states.has(id)) states.set(id, { typed: null, working: false, problem: "" });
    return states.get(id);
  }

  const typed = () => ($("repo-name").value === (shown.repo ?? "") ? null : $("repo-name").value);

  function show(session) {
    if (shown) stateOf(shown.id).typed = typed();
    shown = session;
    if (!session) return;
    $("repo-name").value = stateOf(session.id).typed ?? session.repo ?? "";
    $("repo-read").replaceChildren(...whatWasRead(session).map(drawPart));
    drawState();
  }

  function drawPart({ title, text, items = [] }) {
    const part = make("section", "");
    part.append(make("h4", title));
    if (text) part.append(make("p", text));
    if (items.length) {
      const list = make("ul", "");
      list.append(...items.map((item) => make("li", item, "said")));
      part.append(list);
    }
    return part;
  }

  // The button stays enabled for the focus; read does nothing while it works.
  function drawState() {
    const { working, problem } = stateOf(shown.id);
    $("repo-working").textContent = working ? (isOnGitHub(repoIn($("repo-name").value)) ? "Ideamill is reading the repo." : "Ideamill is choosing the project.") : "";
    $("repo-problem").textContent = problem;
    if (working) $("repo-send").setAttribute("aria-disabled", "true");
    else $("repo-send").removeAttribute("aria-disabled");
  }

  // read reads the repo in the field. An empty field takes the repo out of the session. The
  // person may open another session meanwhile.
  async function read() {
    const { id } = shown;
    const state = stateOf(id);
    if (state.working) return;
    const name = repoIn($("repo-name").value);
    $("repo-name").value = name;
    Object.assign(state, { working: true, problem: "" });
    drawState();
    let session = null;
    try {
      session = await (name ? readRepo(id, name) : changeSession(id, { repo: "" }));
    } catch (error) {
      state.problem = error.message;
    }
    state.working = false;
    const open = shown?.id === id;
    if (session && open) {
      const same = $("repo-name").value === name; // or the person typed on
      shown = { ...shown, repo: session.repo };
      if (same) $("repo-name").value = session.repo ?? "";
      changed(session);
      $("repo-working").textContent = !name ? "The session has no repo now." : isOnGitHub(name) ? "The repo was read." : "The project was chosen. Its files are not read.";
    } else if (session) {
      if (state.typed === name) state.typed = null;
    } else if (open) drawState();
  }

  $("repo-form").addEventListener("submit", (event) => {
    event.preventDefault();
    read();
  });

  return { show };
}
