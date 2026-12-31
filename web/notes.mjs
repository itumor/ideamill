// The form that starts the interview from a file or from pasted text. The server reads the
// formats; the page only refuses early what it would refuse anyway.
import { sendNotes } from "./sessions.mjs";

const maxBytes = 1 << 20;

// problemWith returns a sentence for a file that the server would not take, or "".
export function problemWith({ name, size }) {
  if (!/\.(txt|md|vtt|srt)$/i.test(name)) return "Choose a .txt, .md, .vtt or .srt file, or paste the text.";
  if (size > maxBytes) return "Choose a file of at most 1 MB, or paste the part that matters.";
  if (size === 0) return "Choose a file with text in it: this one is empty.";
  return "";
}

// problemWithText does the same for pasted text.
export function problemWithText(text) {
  if (text.trim() === "") return "Choose a file or paste the text first.";
  if (new TextEncoder().encode(text).length > maxBytes) return "Paste at most 1 MB of text: leave out what does not matter.";
  return "";
}

const $ = (id) => document.getElementById(id);

// startNotes connects the form. send gets {notes, deliver}: a name for the person, and the
// call that sends the notes to the session with an id and returns that session.
export function startNotes(send) {
  const drafts = new Map(); // id of a session -> {file, text} that nobody sent
  let shown = null; // id of the session in the page
  let file = null;

  function choose(next, problem = "") {
    file = next;
    $("notes-chosen").textContent = file ? `File: ${file.name}` : "";
    $("notes-remove").hidden = file === null;
    $("notes-problem").textContent = problem;
  }

  // take keeps a good file. A bad one does not replace it.
  function take(files) {
    const problem = files.length > 1 ? "Choose one file only." : problemWith(files[0]);
    choose(problem ? file : files[0], problem);
    return problem === "";
  }

  function start() {
    const text = $("notes-text").value;
    const chosen = file;
    let problem = "";
    if (!chosen) problem = problemWithText(text);
    else if (text.trim() !== "") problem = "Remove the file or the pasted text: only one of them can be sent.";
    $("notes-problem").textContent = problem;
    if (problem) {
      $(chosen ? "notes-remove" : "notes-text").focus();
      return;
    }
    if (chosen) send({ notes: chosen.name, deliver: (id) => deliverFile(id, chosen) });
    else send({ notes: "the pasted text", deliver: (id) => sendNotes(id, "", text) });
  }

  // show puts the draft of a session into the form.
  function show(id) {
    if (id === shown) return;
    if (shown !== null) drafts.set(shown, { file, text: $("notes-text").value });
    shown = id;
    const draft = drafts.get(id) ?? { file: null, text: "" };
    $("notes-text").value = draft.text;
    $("notes-file").value = "";
    choose(draft.file);
  }

  // forget empties the form after the notes of a session have arrived.
  function forget(id) {
    drafts.delete(id);
    if (id !== shown) return;
    $("notes-text").value = "";
    $("notes-file").value = "";
    choose(null);
  }

  const form = $("notes-form");
  const hasFiles = (event) => [...(event.dataTransfer?.types ?? [])].includes("Files");
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    start();
  });
  $("notes-file").addEventListener("change", () => {
    const { files } = $("notes-file");
    // Without a file the person closed the dialog.
    if (!files.length || !take(files)) $("notes-file").value = "";
  });
  $("notes-remove").dataset.local = "yes"; // works during a round too
  $("notes-remove").addEventListener("click", () => {
    $("notes-file").value = "";
    choose(null);
    $("notes-file").focus(); // this button is gone
  });
  form.addEventListener("dragover", (event) => {
    if (hasFiles(event)) form.className = "dropping";
  });
  form.addEventListener("dragleave", (event) => {
    if (!form.contains(event.relatedTarget)) form.className = "";
  });
  form.addEventListener("drop", (event) => {
    form.className = "";
    if (!hasFiles(event)) return; // dragged text goes into the field
    $("notes-file").value = "";
    if (event.dataTransfer.files.length) take(event.dataTransfer.files);
  });
  // A file that misses the form would replace the page and everything typed into it.
  for (const type of ["dragover", "drop"]) {
    window.addEventListener(type, (event) => { if (hasFiles(event)) event.preventDefault(); });
  }

  return { show, start, forget };
}

// deliverFile reads the file first, because fetch does not tell a file that is gone from a
// server that is gone.
async function deliverFile(id, file) {
  let content;
  try {
    content = await file.arrayBuffer();
  } catch (cause) {
    throw new Error("Choose the file again: it cannot be read.", { cause });
  }
  return sendNotes(id, file.name, content);
}
