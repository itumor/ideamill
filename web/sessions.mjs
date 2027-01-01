// The calls of the page and the address of a session. Nothing here touches the page.

// sessionID returns the id in a hash such as "#/s/0123456789abcdef", or null.
// The server decides whether the id is a good one.
export function sessionID(hash) {
  return /^#\/s\/(.+)$/.exec(hash)?.[1] ?? null;
}

export const sessionHash = (id) => `#/s/${id}`;

// backlogHash is the address of the page with the proposals of all sessions.
export const backlogHash = "#/backlog";

// lessonsHash is the address of the page with the rules that were learned from tickets.
export const lessonsHash = "#/rules";

// active leaves out what is archived and keeps the order of the server, the newest first.
export const active = (sessions) => sessions.filter((s) => !s.archived);
// archived returns only what active leaves out, in the same order.
export const archived = (sessions) => sessions.filter((s) => s.archived);

export const listSessions = () => call("GET", "api/sessions");
export const createSession = (title, mode) => call("POST", "api/sessions", { title, mode });
export const readSession = (id) => call("GET", path(id));
// readHealth returns what works now. signal gives up.
export const readHealth = (signal) => call("GET", "api/health", undefined, signal);
// readSpeech returns {command, model, hint}: how to start the speech server that Ideamill expects. command and model are
// empty where starting one does not help. signal gives up.
export const readSpeech = (signal) => call("GET", "api/speech", undefined, signal);
export const changeSession = (id, change) => call("PATCH", path(id), change);
// readRepo lets the server read a repo, written owner/name, and returns the session with what was read.
export const readRepo = (id, repo) => call("POST", `${path(id)}/repo`, { repo });
// sendMessage runs one round of the interview, which can take minutes, and returns the session.
export const sendMessage = (id, text) => call("POST", `${path(id)}/messages`, { text });
// readStep returns {running, name, began, problem}: what works for the session now. problem is there once, after a step
// whose answer nobody received.
export const readStep = (id) => call("GET", `${path(id)}/step`);
// stopStep ends the step that a page started and returns the same without problem. It can still say running.
export const stopStep = (id) => call("POST", `${path(id)}/step/stop`, {});
// startRun starts the run from one message to a finished specification and returns its state at once. Without a repo the
// one of the session counts.
export const startRun = (id, text, repo) => call("POST", `${path(id)}/quick`, { text, ...(repo ? { repo } : {}) });
// goOnWithRun lets the newest run go on where it ended and returns the same.
export const goOnWithRun = (id) => call("POST", `${path(id)}/quick`, {});
// readRun returns the newest run as {state, reason, began, ended, steps}. state is empty if there was none. A run that is
// ready has target too: {repo, public, problem}, where its issues would go. public is missing if nobody knows who can read it.
// Then it also has decisions: what acceptDecisions takes, and lacking with {decisions, points, others}, why it is not ready.
export const readRun = (id) => call("GET", `${path(id)}/quick`);
// acceptDecisions sends what the card shows under "Your decisions", {plan_sha256, spec_sha256, questions, assumptions}, and
// starts the run that writes it into the plan. It returns the same as startRun. 409 if something is different now.
export const acceptDecisions = (id, view) => call("POST", `${path(id)}/quick/decisions`, view);
// stopRun ends the run and returns the same. It can still say running until the step has ended.
export const stopRun = (id) => call("POST", `${path(id)}/quick/stop`, {});
// sendNotes does the same as sendMessage with a File, or with pasted text and no name. The server reads the
// bytes as they are, because only it knows how to decode them.
export const sendNotes = (id, name, content) =>
  request("POST", `${path(id)}/notes${name ? `?${new URLSearchParams({ name })}` : ""}`, { headers: { "Content-Type": "text/plain" }, body: content });

// makePlan makes the plan from the brief, which can take many minutes, and returns the session.
export const makePlan = (id) => call("POST", `${path(id)}/plan`, {});
// settleQuestions lets the model recommend an answer for each open question of the plan, which can take minutes. With answers, a
// list of {id, question, answer, reason}, it stores exactly these, also in place of one that Ideamill gave by itself. Without
// answers only questions without a stored recommendation go to the model, and with again all of them. It returns
// {session, questions, settled, failed}: questions are those that are left.
export const settleQuestions = (id, answers = [], again = false) =>
  call("POST", `${path(id)}/settle`, answers.length ? { answers } : again ? { again } : {});
// readCode lets the model choose files of the repo for the plan and collect evidence from them, which can take many
// minutes, and returns the session. allow is the tick for a private repo; without it the stored one counts.
export const readCode = (id, repo, allow) => call("POST", `${path(id)}/evidence`, { repo, allow });
// checkAssumptions lets the model compare the technical assumptions of the brief with the code of the repo, which can
// take many minutes, and returns the session with the result in checks.
export const checkAssumptions = (id, hash) => call("POST", `${path(id)}/assumptions`, { plan_sha256: hash });
// confirmAssumptions makes decisions of the assumptions with these numbers, such as S4, word for word and without the model, and
// returns the session.
export const confirmAssumptions = (id, statements) => call("POST", `${path(id)}/assumptions/confirm`, { statements });
// writeSpec lets the model word the criteria of the plan with that hash as requirements, which can take many minutes. It
// returns {plan_sha256, spec_sha256, spec, problems}, and failed if the model did not do all of it.
export const writeSpec = (id, hash) => call("POST", `${path(id)}/spec`, { plan_sha256: hash });
// readSpec returns {plan_sha256, spec_sha256, spec, problems} of the saved plan, which must have requirements.
export const readSpec = (id) => call("GET", `${path(id)}/spec`);
// saveSpec stores the edited spec if the saved plan and its spec still have these hashes, and returns the same.
// takenOut has the reason for each requirement that the person took out, by its number.
export const saveSpec = (id, hash, specHash, spec, takenOut = {}) =>
  call("PUT", `${path(id)}/spec`, { plan_sha256: hash, spec_sha256: specHash, spec, ...(Object.keys(takenOut).length ? { taken_out: takenOut } : {}) });
// needRequirement says that the decision with this number, such as S4, needs a requirement although the model said that it is
// not about the program, and returns the session.
export const needRequirement = (id, statement) => call("DELETE", `${path(id)}/no_requirement/${encodeURIComponent(statement)}`);
// refuseDetail says that nobody needs the requirement with this number, such as R4, which Ideamill added as a careful detail, and
// returns the session.
export const refuseDetail = (id, requirement) => call("DELETE", `${path(id)}/details/${encodeURIComponent(requirement)}`);
// writeDesign lets the model write the technical design of the plan with that hash, which can take minutes. It returns
// the same as writeSpec; after a failure nothing new is stored, and failed says so.
export const writeDesign = (id, hash) => call("POST", `${path(id)}/design`, { plan_sha256: hash });
// reviewSpec lets a model that does not know how the specification of the plan with that hash was made look for gaps in it,
// which can take minutes. It stores what was found and returns the same as readQuality.
export const reviewSpec = (id, hash) => call("POST", `${path(id)}/review`, { plan_sha256: hash });
// improveSpec corrects the specification of the plan with that hash until it is good enough, which can take an hour, and
// stores the best one. It returns the same as readQuality with {stop, rounds, calls, asked, changed}: why it ended, and how
// many questions are new.
export const improveSpec = (id, hash) => call("POST", `${path(id)}/improve`, { plan_sha256: hash });
// readImproving returns {running, round, limit, calls}: how far improveSpec is.
export const readImproving = (id) => call("GET", `${path(id)}/improve`);
// stopImproving ends improveSpec, which then stores the best specification so far and answers.
export const stopImproving = (id) => call("POST", `${path(id)}/improve/stop`, {});
// instructPlan asks the model what an instruction changes, which can take minutes. It returns
// {plan_sha256, changes, left_out} and stores nothing. left_out has {wish, why} for each part that was not done.
// signal gives up, and that ends the work in the server too.
export const instructPlan = (id, instruction, signal) => call("POST", `${path(id)}/plan`, { instruction }, signal);
// takeOver applies the changes to the plan with that hash and returns the session.
export const takeOver = (id, hash, changes) => call("POST", `${path(id)}/plan/changes`, { plan_sha256: hash, changes });
// savePlan stores the edited plan if the saved one still has the given hash.
export const savePlan = (id, plan, hash) => call("PUT", `${path(id)}/plan?${new URLSearchParams({ plan_sha256: hash })}`, plan);
// readReadiness returns the saved plan with its hash, errors, scores and waves.
export const readReadiness = (id) => call("GET", `${path(id)}/readiness`);
// readTrace returns {plan_sha256, spec_sha256, links, gaps, needed, covered}: how the statements lead to tickets and tests, and
// what is missing on the way. 404 if the plan has no specification.
export const readTrace = (id) => call("GET", `${path(id)}/trace`);
// readQuality returns {plan_sha256, spec_sha256, score, threshold, categories, findings, failed, checks}: the points of the
// specification and why it lost some, the worst reason first, and each check that must pass before a release. 404 if the plan has no specification.
export const readQuality = (id) => call("GET", `${path(id)}/quality`);
// readRevisions returns {revisions}, the newest first: how good the specification was before and after each run of improving.
// Each has a hash, which names it for compareRevisions.
export const readRevisions = (id) => call("GET", `${path(id)}/revisions`);
// compareRevisions returns {before, after, change, categories, findings, requirements}: what is different from the revision
// with the hash a to the one with the hash b.
export const compareRevisions = (id, a, b) => call("GET", `${path(id)}/revisions?${new URLSearchParams({ a, b })}`);
// approvePlan approves the plan with that hash. specHash is the one of its requirements, if it has some.
export const approvePlan = (id, hash, specHash) =>
  call("POST", `${path(id)}/approve`, { plan_sha256: hash, ...(specHash ? { spec_sha256: specHash } : {}) });

// readOpenSpec returns the saved plan as a Blob: a ZIP archive with OpenSpec files.
export const readOpenSpec = (id) => request("GET", `${path(id)}/openspec.zip`, {}, (response) => response.blob());

// publishPlan creates the issues of the plan with that hash in the repo, which can take minutes,
// or only says what it would create. It returns the lists, the repo, whether it is public, and a warning if no factory
// gets these tickets yet.
export const publishPlan = (id, hash, repo, dryRun) => call("POST", `${path(id)}/publish`, { dry_run: dryRun, plan_sha256: hash, repo });

// readNewRepo returns {owner}: to whom a new repo would belong, which is the owner of the token. It creates nothing.
export const readNewRepo = (id) => call("GET", `${path(id)}/newrepo`);

// createRepo creates the repo {owner, name, private, license} for the approved plan with that hash, after the person
// confirmed it, or goes on with it after a break. It returns {repo, private, commit}.
export const createRepo = (id, hash, { owner, name, private: closed, license }) =>
  call("POST", `${path(id)}/newrepo`, { plan_sha256: hash, owner, name, private: closed, license, confirmed: true });

// releaseTickets gives the tickets with these keys to Proofmill, which can take minutes. It returns
// {released, already, not_released}: lists of what became of each ticket. If the specification is not ready, the error has lack:
// {decisions, points, others}, as numbers.
export const releaseTickets = (id, hash, repo, keys) => call("POST", `${path(id)}/release`, { plan_sha256: hash, repo, keys });

// lookAtProgress lets the server ask GitHub what became of the published issues, which can take a minute. It
// returns {progress}: the key of an epic or a ticket -> {state, cause, pull, reason, author, read}. It writes nothing to GitHub.
export const lookAtProgress = (id) => call("POST", `${path(id)}/progress`, {});

// sendFeedback runs one round about what a person says of the published result, which can take minutes, and returns the
// session. what is {text, ticket}, with an empty ticket for the whole, or {text, answers} for the answer to the question of
// the feedback with that number. signal gives up, as above.
export const sendFeedback = (id, what, signal) => call("POST", `${path(id)}/feedback`, what, signal);

// bringSpecification puts the OpenSpec files of the published plan with that hash on a branch of the repo and
// opens a pull request, or updates the open one. It returns {number, branch, commit, created, edited}.
export const bringSpecification = (id, hash, repo) => call("POST", `${path(id)}/specification`, { plan_sha256: hash, repo });

// chooseDouble stores what to do with a ticket that looks like an old issue, {plan_sha256, repo, key,
// number, choice}, and returns the session. It writes nothing to GitHub.
export const chooseDouble = (id, choice) => call("PUT", `${path(id)}/doubles`, choice);

// readBacklog returns {proposals}, the oldest first. Each has the repo and the title of its session beside it.
export const readBacklog = () => call("GET", "api/backlog");
// lookForProposals lets the model propose the next steps from what is new, which can take minutes, and returns the same.
export const lookForProposals = () => call("POST", "api/backlog", {});
// decideProposal returns the proposal. decision is accept, later or back, or reject with {reason}. After accept,
// started is the id of the new session; a second accept returns the same one.
export const decideProposal = (id, decision, more = {}) => call("POST", `api/backlog/${encodeURIComponent(id)}/${decision}`, more);

// readWatch returns {working, repos, log}: the settings of the looks by itself with what was used, and the log, the newest first.
export const readWatch = () => call("GET", "api/watch");
// saveWatch stores {repo, on, every, calls, open, publish} and returns the same as readWatch.
export const saveWatch = (settings) => call("PUT", "api/watch", settings);
// stopWatch ends what runs, turns everything off for all repos and returns the same.
export const stopWatch = () => call("POST", "api/watch/stop", {});

// readLessons returns {rules, comparison}, the oldest rule first. Each has how the tickets did before and after it.
export const readLessons = () => call("GET", "api/lessons");
// lookForLessons lets the model propose rules from the results of the tickets, which can take minutes, and returns the same.
export const lookForLessons = () => call("POST", "api/lessons", {});
// decideLesson returns the same after a decision, which is accept, reject or off.
export const decideLesson = (id, decision) => call("POST", `api/lessons/${encodeURIComponent(id)}/${decision}`, {});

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

// call sends body as JSON, or as it is when it is a form. signal gives up.
function call(method, url, body, signal) {
  const more = signal ? { signal } : {};
  if (body instanceof FormData) {
    more.body = body; // the browser writes the header, which names the border of the parts
  } else if (body !== undefined) {
    more.headers = { "Content-Type": "application/json" };
    more.body = JSON.stringify(body);
  }
  return request(method, url, more);
}

// lackOf reads the numbers that stand beside a refused release, or returns undefined.
function lackOf(response) {
  const text = response.headers?.get("Ideamill-Lacking");
  return text ? Object.fromEntries([...text.matchAll(/(\w+)=(\d+)/g)].map(([, name, n]) => [name, Number(n)])) : undefined;
}

// request returns the answer. The message of its error is a sentence for the person, and
// its status is the one of the answer. read takes the content out of a good answer; an error is always JSON.
async function request(method, url, more = {}, read = (response) => response.json()) {
  if (isBareFile()) throw new Error("Start Ideamill and open the address that it prints: this page is only a file.");
  let response;
  try {
    response = await fetch(url, { method, ...more });
  } catch (cause) {
    throw new Error("Check that Ideamill is running: it does not answer.", { cause });
  }
  let answer;
  try {
    answer = await (response.ok ? read(response) : response.json());
  } catch (cause) {
    throw new Error("Load the page again: the answer of Ideamill cannot be read.", { cause });
  }
  if (!response.ok) {
    const error = new Error(answer?.error ?? `Try again: Ideamill answered with status ${response.status}.`);
    const lack = lackOf(response);
    throw Object.assign(error, { status: response.status }, lack && { lack });
  }
  return answer;
}
