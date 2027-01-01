// The chat "Quick start": one field for the idea, the course of the run, and the earlier chats beside it. The rules are
// in quick.mjs. Before its address is opened this module only adds listeners and calls nothing.
import { smallChoices } from "./interview.mjs";
import { askEvery, canGoOn, chatsOf, earlierLines, endingOf, hasNews, isAtEnd, newestChanges, quickHash, quickID, stateName, stepLines, textOf, titleOf } from "./quick.mjs";
import { startQuickVoice } from "./quickvoice.mjs";
import { summaryText } from "./roadmap.mjs";
import { drawEarlier, startRoadmap } from "./roadmappage.mjs";
import { acceptDecisions, changeSession, createSession, goOnWithRun, readRun, readSession, startRun, stopRun } from "./sessions.mjs";

const $ = (id) => document.getElementById(id);
const marks = { working: "…", done: "✓", problem: "!" };
const spoken = { working: "", done: "", problem: "Problem: " };

// startQuick returns the part for app.mjs. refresh reads the list of the sessions again, which then comes to list.
export function startQuick(refresh) {
  let shown = null; // the id of the chat on the page, "" for a new one
  let run = null; // its newest run as the server said it last
  let session = null; // its session, read when the text or the plan is needed
  let text = ""; // what the person said for that run
  let lines = new Map(); // key of a line -> {item, said}
  let fresh = true; // the lines of this chat were not drawn yet, so they are not news
  let prepared = null; // {id, title} of a session that was created, but whose run was refused
  let busy = false; // a run is being started
  let stopping = false;
  let turn = 0; // counts looks, so that a late answer for another chat or an older one does not win
  let timer;
  let media = null;
  let sessions = [];
  const drafts = new Map(); // id of a chat -> what was typed there and not sent

  function open() {
    const id = quickID(location.hash);
    if (!media) {
      media = window.matchMedia("(max-width: 40rem)");
      showSide(!media.matches);
      media.addEventListener("change", () => { if (media.matches) showSide(false); });
    }
    if (id !== shown) {
      voice.close(); // what was said belongs to the chat in which it was said
      if (shown !== null) drafts.set(shown, { text: $("quick-text").value, repo: $("quick-repo").value });
      const draft = drafts.get(id);
      $("quick-text").value = draft?.text ?? "";
      $("quick-repo").value = draft?.repo ?? "";
      if (media.matches) showSide(false);
      reset(id);
      say("");
    }
    grow();
    draw();
    drawChats();
    voice.open();
    if (id) watch(id);
    else $("quick-text").focus();
  }

  // close ends the looking. The run goes on without the page.
  function close() {
    turn++;
    clearTimeout(timer);
  }

  // leave is called when the address changes, which can lead to another chat or to the same one.
  function leave() {
    close();
    roadmap.leave();
    if (quickID(location.hash) === null) voice.close();
  }

  function reset(id) {
    close();
    shown = id;
    run = session = null;
    text = "";
    stopping = false;
    fresh = true;
    for (const { item } of lines.values()) item.remove();
    lines = new Map();
    $("quick-news").textContent = "";
    roadmap.show(null);
  }

  function say(problem) {
    $("quick-problem").textContent = problem;
  }

  // watch asks for the state with call and then again every two seconds while the run works.
  async function watch(id, call = readRun) {
    close();
    const mine = turn;
    try {
      const now = await call(id);
      if (mine !== turn) return;
      // The session is read after the run, so a run that is ready has its plan there, and a changed plan what changed.
      const read = !session || now.state === "ready" || hasNews(session, run, now) ? await readSession(id) : session;
      if (mine !== turn) return;
      if (!session) {
        text = textOf(read);
        if (!$("quick-repo").value && !drafts.has(id)) $("quick-repo").value = read.repo ?? "";
      }
      const before = run?.state;
      session = read;
      run = now;
      say(now.state ? "" : "Type an idea: no Quick start ran in this session yet.");
      draw();
      if (before && before !== now.state) refresh();
      const card = await roadmap.show(session, run);
      if (mine !== turn) return;
      // Only an end that came while the person watched is news. Nobody wants to hear the old one after a reload. The summary of
      // the card is read in the same call, because a second one would cut off the first.
      if (before === "running" && now.state !== "running") voice.read([endingOf(run, session.plan), summaryText(card ?? {})].filter(Boolean).join(" "));
    } catch (error) {
      if (mine !== turn) return;
      stopping = false;
      say(error.message);
      draw();
      if (error.status === 404) return;
    }
    if (run?.state === "running") timer = setTimeout(() => watch(id), askEvery);
  }

  async function send() {
    const typed = $("quick-text").value;
    if (busy || run?.state === "running") return;
    if (!typed.trim()) {
      say("Type what you want to build first.");
      $("quick-text").focus();
      return;
    }
    const from = shown;
    voice.hush(); // the old ending does not matter any more
    close();
    const mine = turn;
    busy = true;
    say("");
    draw();
    try {
      const id = from || await prepare(titleOf(typed));
      const started = await startRun(id, typed, $("quick-repo").value.trim());
      if (!from) prepared = null;
      drafts.delete(from);
      if (shown === from && $("quick-text").value === typed) $("quick-text").value = "";
      refresh();
      if (mine !== turn) return; // the person went on to something else
      reset(id);
      run = started;
      text = typed;
      fresh = false; // the first step is news
      busy = false;
      draw();
      grow();
      if (from) watch(id);
      else location.hash = quickHash(id); // opens it, and there the looking begins
    } catch (error) {
      if (!from && error.status === 404) prepared = null; // the next try makes a new one
      if (mine === turn) say(error.message);
    } finally {
      busy = false;
      if (shown !== null) draw();
    }
  }

  // accept sends the decisions of the card and goes on with the run that they start. An error comes back to the card.
  async function accept(id, view, words) {
    if (busy || run?.state === "running") return;
    voice.hush();
    close();
    const mine = turn;
    busy = true;
    say("");
    draw();
    try {
      const started = await acceptDecisions(id, view);
      refresh();
      if (mine !== turn) return; // the person went on to something else
      reset(id);
      run = started;
      text = words;
      fresh = false; // the first step is news
      busy = false;
      draw();
      $("quick-text").focus(); // the button is gone
      watch(id);
    } finally {
      busy = false;
      if (shown !== null) draw();
    }
  }

  // prepare returns the id of a new session, or of the one that is left from a refused start.
  async function prepare(title) {
    if (!prepared) {
      const { id } = await createSession(title, "autonomous");
      prepared = { id, title };
    } else if (prepared.title !== title) {
      await changeSession(prepared.id, { title });
      prepared.title = title;
    }
    return prepared.id;
  }

  async function goOn() {
    if (busy) return;
    voice.hush();
    busy = true;
    say("");
    draw();
    await watch(shown, goOnWithRun);
    busy = false;
    draw();
  }

  function stop() {
    stopping = true;
    draw();
    watch(shown, stopRun);
  }

  // draw brings the page to the present state. A line that did not change is not touched, and only what is new is announced.
  function draw() {
    const box = $("quick-scroll");
    const follow = fresh || isAtEnd(box);
    const running = run?.state === "running";
    if (!running) stopping = false;
    const focused = document.activeElement;

    const wanted = stepLines(run);
    if (text) wanted.unshift({ key: "person", state: "person", name: "", text });
    wanted.unshift(...earlierLines(session));
    wanted.push(...newestChanges(session).map((line) => ({ ...line, key: `change-${line.key}`, name: "" })));
    const ending = endingOf(run, session?.plan);
    if (ending) wanted.push({ key: "ending", state: "ending", name: "", text: ending });

    const choices = session ? smallChoices(session) : []; // an earlier card shows them apart
    const keys = new Set(wanted.map(({ key }) => key));
    for (const [key, { item }] of lines) {
      if (keys.has(key)) continue;
      item.remove();
      lines.delete(key);
    }
    const news = [];
    for (const line of wanted) {
      const said = line.card ? JSON.stringify([line.card, choices]) : `${spoken[line.state] ?? ""}${line.name ? `${line.name}: ` : ""}${line.text}`;
      const old = lines.get(line.key);
      if (old?.said === said && old.state === line.state) continue;
      const item = old?.item ?? document.createElement("li");
      fill(item, line, choices);
      if (!old) $("quick-lines").append(item);
      lines.set(line.key, { item, said, state: line.state });
      if (line.state !== "person" && !line.quiet) news.push(said);
    }
    // A new line stands at the end. The order is only wrong when what came before is read later, or a step begins after the changes.
    const items = wanted.map(({ key }) => lines.get(key).item);
    if (items.some((item, i) => $("quick-lines").children[i] !== item)) $("quick-lines").replaceChildren(...items);
    if (news.length && !fresh) $("quick-news").textContent = news.join(" ");
    if (wanted.length) fresh = false;

    $("quick-question").hidden = Boolean(shown);
    box.hidden = !shown;
    $("quick-send").hidden = running;
    $("quick-send").setAttribute("aria-disabled", String(busy));
    $("quick-stop").hidden = !running;
    $("quick-stop").textContent = stopping ? "Stopping" : "Stop";
    $("quick-goon").hidden = !canGoOn(run);
    $("quick-goon").setAttribute("aria-disabled", String(busy));
    $("quick-details").hidden = !shown;
    if (shown) $("quick-details").href = `#/s/${shown}`;
    // A control that is hidden loses the focus, so the field gets it.
    if (["quick-send", "quick-stop", "quick-goon"].some((id) => $(id) === focused && $(id).hidden)) $("quick-text").focus();
    if (follow) box.scrollTop = box.scrollHeight;
  }

  function fill(item, { state, name, text: content, card }, choices) {
    item.className = `quick-${state}`;
    if (card) {
      item.replaceChildren(drawEarlier(card, choices));
      return;
    }
    if (!(state in marks)) {
      item.textContent = content;
      return;
    }
    const mark = document.createElement("span");
    mark.className = "quick-mark";
    mark.setAttribute("aria-hidden", "true");
    mark.textContent = marks[state];
    const words = document.createElement("span");
    if (spoken[state]) {
      const hint = document.createElement("span");
      hint.className = "spoken";
      hint.textContent = spoken[state];
      words.append(hint);
    }
    const title = document.createElement("strong");
    title.textContent = name;
    words.append(title, ` ${content}`);
    item.replaceChildren(mark, words);
  }

  function showSide(visible) {
    $("quick-side").hidden = !visible;
    $("quick-toggle").setAttribute("aria-expanded", String(visible));
  }

  function drawChats() {
    const chats = chatsOf(sessions);
    const list = $("quick-chats");
    const focused = [...list.children].map((item) => item.children[0]).find((link) => link === document.activeElement)?.href;
    const links = chats.map(({ id, title, quick_state: state }) => {
      const link = document.createElement("a");
      link.href = quickHash(id);
      if (id === shown) link.setAttribute("aria-current", "page");
      const name = document.createElement("span");
      name.textContent = title;
      const small = document.createElement("small");
      small.textContent = stateName(state);
      link.append(name, " ", small);
      return link;
    });
    list.replaceChildren(...links.map((link) => {
      const item = document.createElement("li");
      item.append(link);
      return item;
    }));
    $("quick-none").hidden = chats.length > 0;
    if (shown === "") $("quick-new").setAttribute("aria-current", "page");
    else $("quick-new").removeAttribute("aria-current");
    if (focused) links.find((link) => link.href === focused)?.focus();
  }

  // grow makes the field as high as its text. The style sheet sets the limit, and there the field scrolls.
  function grow() {
    const field = $("quick-text");
    field.style.height = "auto";
    field.style.height = `${field.scrollHeight}px`;
  }

  const roadmap = startRoadmap({
    accept,
    reload: (id) => (id === shown && id === quickID(location.hash) ? watch(id) : undefined),
    announce: (news) => { if ($("quick-news").textContent !== news) $("quick-news").textContent = news; },
  });

  const voice = startQuickVoice({
    chat: () => shown,
    changed: grow,
    canSend: () => !busy && run?.state !== "running",
    send,
  });

  $("quick-form").addEventListener("submit", (event) => {
    event.preventDefault();
    send();
  });
  $("quick-text").addEventListener("keydown", (event) => {
    // While letters are being composed, as in Japanese, Enter only accepts them.
    if (event.key !== "Enter" || event.shiftKey || event.isComposing) return;
    event.preventDefault();
    send();
  });
  $("quick-text").addEventListener("input", grow);
  $("quick-stop").addEventListener("click", stop);
  $("quick-goon").addEventListener("click", goOn);
  $("quick-toggle").addEventListener("click", () => showSide($("quick-side").hidden));
  $("quick-new").addEventListener("click", () => {
    if (shown !== "") return; // the address changes and opens it
    if (media.matches) showSide(false);
    $("quick-text").focus();
  });

  return {
    open,
    close: leave,
    focus: () => $("quick-text").focus(),
    // list takes the sessions as the server lists them.
    list(all) {
      sessions = all;
      if (shown !== null) drawChats();
    },
  };
}
