// Says on the page whether the words for the model stay on this machine, and whether this is only a demo.
import { readHealth } from "./sessions.mjs";

const words = document.getElementById("words");
let sentence;
try {
  // Both fields are missing when they say nothing: the words stay, and it is no demo.
  const { llm_sends_to: receiver, demo } = await readHealth();
  sentence = receiver ? `Your words to the model go to ${receiver}.` : "Your words to the model stay on this machine.";
  if (demo) {
    sentence = `This is a demo: the answers are recorded, and the GitHub lives only in the memory of this program. ${sentence}`;
    // The issues have addresses on github.com, where they do not exist. The middle button sends auxclick.
    for (const kind of ["click", "auxclick"]) document.addEventListener(kind, stayHere, true);
  }
} catch {
  sentence = "It is not known where your words to the model go.";
}
words.textContent = sentence;

// stayHere stops a click on a link that leads to another host.
function stayHere(event) {
  const link = event.target?.closest?.("a[href]");
  if (!link || new URL(link.href, location.href).origin === location.origin) return;
  event.preventDefault();
  words.textContent = `This is a demo, so the link to ${new URL(link.href, location.href).host} was not opened: what it names is only in the memory of this program.`;
}
