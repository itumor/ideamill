// Says on the page whether the words for the model stay on this machine.
import { readHealth } from "./sessions.mjs";

let sentence;
try {
  // The field is missing when the words stay.
  const { llm_sends_to: receiver } = await readHealth();
  sentence = receiver ? `Your words to the model go to ${receiver}.` : "Your words to the model stay on this machine.";
} catch {
  sentence = "It is not known where your words to the model go.";
}
document.getElementById("words").textContent = sentence;
