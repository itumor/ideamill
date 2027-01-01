// The message of each idea that is not sent yet, and the answers typed under "Still to decide", kept in sessionStorage so that it is there after the page is loaded again.
// A browser can refuse the storage or have none. Then nothing is kept, and everything else works.
const keyOf = (id) => `ideamill.draft.${id}`;
const answersKeyOf = (id) => `ideamill.answers.${id}`;

const none = () => ({ text: "", sending: null });

// readDraft returns {text, sending}. sending is null, or {text, after}: words that were on their way to the server when the
// session had that many messages.
export function readDraft(id) {
  try {
    const { text, sending } = JSON.parse(window.sessionStorage.getItem(keyOf(id))) ?? none();
    if (typeof text !== "string") return none();
    return { text, sending: typeof sending?.text === "string" && Number.isInteger(sending.after) ? sending : null };
  } catch {
    return none();
  }
}

// keepDraft stores the same, or removes it when there are no words.
export function keepDraft(id, { text, sending }) {
  try {
    if (text === "") window.sessionStorage.removeItem(keyOf(id));
    else window.sessionStorage.setItem(keyOf(id), JSON.stringify({ text, sending }));
  } catch {
    // The words stay in the page until it closes.
  }
}

// readAnswers returns the answers that were typed in that session and not sent: a Map from the id of a question to the text.
export function readAnswers(id) {
  try {
    const kept = JSON.parse(window.sessionStorage.getItem(answersKeyOf(id))) ?? {};
    return new Map(Object.entries(kept).filter(([, text]) => typeof text === "string"));
  } catch {
    return new Map();
  }
}

// keepAnswers stores the same, or removes it when there is none.
export function keepAnswers(id, answers) {
  try {
    if (answers.size === 0) window.sessionStorage.removeItem(answersKeyOf(id));
    else window.sessionStorage.setItem(answersKeyOf(id), JSON.stringify(Object.fromEntries(answers)));
  } catch {
    // The words stay in the page until it closes.
  }
}

// hasArrived tells whether the words that were on their way are one of the messages that came since.
export const hasArrived = (sending, messages = []) =>
  sending !== null && messages.slice(sending.after).some(({ role, text }) => role === "person" && text.trim() === sending.text.trim());
