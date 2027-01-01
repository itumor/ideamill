// A new repo for an approved plan that has none. The person fills in the form, sees the full name and who can read
// the repo, and confirms. After a break "Go on" finishes the same repo. Then it is published as usual.
import { createRepo, readReadiness, readSession } from "./sessions.mjs";

const fields = ["owner", "name", "visibility", "license"];
const licenses = new Map([
  ["", "No licence"], ["apache-2.0", "Apache License 2.0"], ["mit", "MIT License"], ["bsd-2-clause", "BSD 2-Clause License"],
  ["bsd-3-clause", "BSD 3-Clause License"], ["mpl-2.0", "Mozilla Public License 2.0"], ["lgpl-3.0", "GNU LGPL 3.0"],
  ["gpl-3.0", "GNU GPL 3.0"], ["agpl-3.0", "GNU AGPL 3.0"], ["unlicense", "The Unlicense"],
]);

// unfinishedOf returns the repo that was begun and is not finished, as {owner, name, private, license}, or null.
export function unfinishedOf(session) {
  const [entry] = Object.entries(session?.new_repos ?? {});
  if (!entry) return null;
  const [repo, { private: closed, license = "" }] = entry;
  const [owner, name] = repo.split("/");
  return { owner, name, private: closed, license };
}

// canCreate: the plan is approved, and neither a repo nor issues belong to the session.
export const canCreate = ({ plan, stage, repo, issues }) =>
  Boolean(plan) && (stage === "approved" || stage === "published") && !repo && Object.keys(issues ?? {}).length === 0;

// wantedOf reads the values of the form. Everything but a clear "public" is private.
export const wantedOf = ({ owner, name, visibility, license }) =>
  ({ owner: owner.trim(), name: name.trim(), private: visibility !== "public", license });

// nameProblem says what is wrong with the name, or returns "". The server checks it again.
export function nameProblem({ owner, name }) {
  if (!/^[a-z0-9][a-z0-9-]*$/i.test(owner)) return "Write the owner with letters, digits and hyphens: your name on GitHub, or that of an organisation.";
  if (!/^[\w.-]+$/.test(name) || /^\.{1,2}$/.test(name)) return "Write the name of the repo with letters, digits, hyphens, dots and underscores.";
  return "";
}

const nameLimit = 50; // characters of a proposed name; GitHub allows 100

// nameFrom proposes a name for the repo from the title of the idea. nameProblem accepts it, whatever the title is.
export function nameFrom(title) {
  const words = (title ?? "").normalize("NFKD").replace(/\p{M}+/gu, "").toLowerCase().split(/[^a-z0-9]+/).filter(Boolean);
  let name = (words.shift() ?? "new-idea").slice(0, nameLimit);
  for (const word of words) {
    if (name.length + 1 + word.length > nameLimit) break;
    name += `-${word}`;
  }
  return name;
}

const readers = (wanted) => (wanted.private ? "only people with access to it can read it" : "everybody can read it");
const kindOf = (wanted) => (wanted.private ? "private" : "public");

// fullName names a new repo with who can read it, such as "private repo octo/shop".
export const fullName = (wanted) => `${kindOf(wanted)} repo ${wanted.owner}/${wanted.name}`;

// contentsOf says who can read a new repo and what it gets.
export function contentsOf(wanted) {
  const license = wanted.license ? `the licence ${licenses.get(wanted.license) ?? wanted.license}` : "no licence";
  return `It is ${kindOf(wanted)}: ${readers(wanted)}. It gets ${license}, a README with the brief, docs/roadmap.md with the plan, and the OpenSpec files.`;
}

// question says what will be created, before the person confirms.
export const question = (wanted) => `Create the ${fullName(wanted)} on GitHub? ${contentsOf(wanted)}`;

// begunText says that a new repo is not finished. button is what goes on with it.
export const begunText = (begun, button) =>
  `The ${fullName(begun)} was begun and is not finished: ${readers(begun)}. Press ${button}: it is not created twice.`;

const $ = (id) => document.getElementById(id);

function write(id, text) {
  if ($(id).textContent !== text) $(id).textContent = text; // or a screen reader says it again
}

// startNewRepo connects the controls. changed gets the session after a call. The result's
// show draws a session, or puts it away for null.
export function startNewRepo(changed) {
  const states = new Map(); // id of a session -> what the page knows about its new repo
  let shown = null;

  function stateOf(id) {
    if (!states.has(id)) {
      states.set(id, {
        typed: { owner: "", name: "", visibility: "private", license: "" },
        asked: null, // what stands in the question to the person, with the plan that it is about
        working: false, problem: "", done: "",
        made: "", // the repo that done is about
      });
    }
    return states.get(id);
  }

  const typedNow = () => Object.fromEntries(fields.map((field) => [field, $(`newrepo-${field}`).value]));

  function show(session) {
    if (shown && shown.id !== session?.id) stateOf(shown.id).typed = typedNow();
    const other = shown?.id !== session?.id;
    shown = session;
    if (!session) return;
    if (other) for (const field of fields) $(`newrepo-${field}`).value = stateOf(session.id).typed[field];
    draw();
  }

  const planOf = ({ plan }) => JSON.stringify(plan);

  // ask shows what will be created. Nothing is sent.
  function ask() {
    const state = stateOf(shown.id);
    if (state.working) return;
    const wanted = wantedOf(typedNow());
    state.problem = nameProblem(wanted);
    state.asked = state.problem ? null : { wanted, plan: planOf(shown) };
    draw();
    if (state.asked) $("newrepo-question").focus();
  }

  function back() {
    const state = stateOf(shown.id);
    if (state.working) return;
    state.asked = null;
    draw();
    $("newrepo-ask").focus();
  }

  // typing takes the question away, because it is about other values.
  function typing() {
    const state = stateOf(shown.id);
    if (state.working || !state.asked) return;
    state.asked = null;
    draw();
  }

  function confirm() {
    const { asked } = stateOf(shown.id);
    if (asked && asked.plan === planOf(shown)) create(asked.wanted);
  }

  // goOn repeats what the person confirmed before the break.
  function goOn() {
    const wanted = unfinishedOf(shown);
    if (wanted) create(wanted);
  }

  // create sends one call at a time. The person may open another session meanwhile.
  async function create(wanted) {
    const { id } = shown;
    const before = planOf(shown);
    const state = stateOf(id);
    if (state.working) return;
    Object.assign(state, { working: true, problem: "", done: "" });
    draw();
    try {
      const { plan, plan_sha256: hash } = await readReadiness(id); // the hash belongs to this plan
      if (planOf({ plan }) !== before) throw new Error("Look at the plan again, then create the repo: it was changed meanwhile.");
      const { repo } = await createRepo(id, hash, wanted);
      Object.assign(state, { done: `The repo ${repo} was created. Look now at what will be published there.`, made: repo });
    } catch (error) {
      state.problem = error.message;
    }
    let session = null;
    try {
      session = await readSession(id); // it has the repo, or how far it got
    } catch (error) {
      state.problem ||= error.message;
    }
    Object.assign(state, { working: false, asked: null });
    if (shown?.id !== id) return;
    if (session) changed(session); // calls show
    else draw();
    // The button that was pressed is gone, and the focus with it.
    if (state.done) $("publish-look").focus();
    else if (!$("newrepo").hidden) $(unfinishedOf(shown) ? "newrepo-go" : "newrepo-ask").focus();
  }

  function draw() {
    const state = stateOf(shown.id);
    const { working } = state;
    write("newrepo-done", state.done && shown.repo === state.made ? state.done : "");
    $("newrepo").hidden = !canCreate(shown);
    if (!canCreate(shown)) return;
    const begun = unfinishedOf(shown);
    if (!working && state.asked && (begun || state.asked.plan !== planOf(shown))) state.asked = null;
    const { asked } = state;
    $("newrepo-form").hidden = Boolean(begun) || working;
    $("newrepo-confirm").hidden = Boolean(begun) || !asked;
    $("newrepo-begun").hidden = !begun;
    write("newrepo-question", asked ? question(asked.wanted) : "");
    write("newrepo-create", asked ? `Create ${asked.wanted.owner}/${asked.wanted.name}` : "Create the repo");
    write("newrepo-state", begun ? begunText(begun, "“Go on”") : "");
    // The buttons stay enabled for the focus; they do nothing while a call runs.
    for (const id of ["newrepo-create", "newrepo-back", "newrepo-go"]) {
      if (working) $(id).setAttribute("aria-disabled", "true");
      else $(id).removeAttribute("aria-disabled");
    }
    write("newrepo-working", working ? "Ideamill is creating the repo and its first files. This takes a few seconds." : "");
    write("newrepo-problem", state.problem);
  }

  $("newrepo-form").addEventListener("submit", (event) => {
    event.preventDefault();
    ask();
  });
  for (const field of fields) $(`newrepo-${field}`).addEventListener("input", typing);
  $("newrepo-create").addEventListener("click", confirm);
  $("newrepo-back").addEventListener("click", back);
  $("newrepo-go").addEventListener("click", goOn);

  return { show };
}
