// The parts of a conversation without sound and page: what is read aloud, when a recording
// ends, which state follows, and what a short answer means. voice.mjs connects them.
import { acceptAll, answerTo, plainWords } from "./interview.mjs";

export const silenceTime = 1500; // ms

// Frequent words that tell languages apart, and the words that Ideamill adds itself.
const languages = {
  en: { frequent: "the and is are of to you your what which with for that this should it who", question: "Question", recommended: "Recommended" },
  de: { frequent: "der die das und ist sind nicht du dein deine sie was welche mit für ein eine soll wer wie oder", question: "Frage", recommended: "Empfohlen" },
  fr: { frequent: "le la les et est sont pas vous votre que quel quelle avec pour une des dans qui", question: "Question", recommended: "Recommandé" },
  es: { frequent: "el la los las y es son no tu que qué cuál con para una por quién", question: "Pregunta", recommended: "Recomendado" },
  it: { frequent: "il la gli e è sono non tu che quale con per una di chi", question: "Domanda", recommended: "Consigliato" },
  pt: { frequent: "o os as e é são não você seu que qual com para uma por quem", question: "Pergunta", recommended: "Recomendado" },
  nl: { frequent: "de het en is zijn niet je jouw wat welke met voor een van wie moet", question: "Vraag", recommended: "Aanbevolen" },
};
const scripts = [
  ["ja", /[\p{Script=Hiragana}\p{Script=Katakana}]/gu],
  ["ko", /\p{Script=Hangul}/gu],
  ["zh", /\p{Script=Han}/gu],
  ["ru", /\p{Script=Cyrillic}/gu],
  ["el", /\p{Script=Greek}/gu],
  ["ar", /\p{Script=Arabic}/gu],
  ["he", /\p{Script=Hebrew}/gu],
  ["hi", /\p{Script=Devanagari}/gu],
];

// languageOf guesses the language of a text. Without a hint it is English, like the page.
export function languageOf(text) {
  const letters = text.match(/\p{L}/gu)?.length ?? 0;
  for (const [language, letter] of scripts) {
    // Names and terms in Latin letters are common in every language.
    if ((text.match(letter)?.length ?? 0) > letters / 5) return language;
  }
  const words = text.toLowerCase().match(/\p{L}+/gu) ?? [];
  let best = "en";
  let most = 0;
  for (const [language, { frequent }] of Object.entries(languages)) {
    const known = new Set(frequent.split(" "));
    const count = words.filter((word) => known.has(word)).length;
    if (count > most) [best, most] = [language, count];
  }
  return best;
}

// withoutMarkdown keeps the words and takes the signs away.
export function withoutMarkdown(text) {
  const lines = text.split(/\r?\n/)
    .filter((line) => !/^\s*(```|~~~)/.test(line)) // the fences of code
    .filter((line) => !/^\s*([-*_=])(\s*\1){2,}\s*$/.test(line)) // rules and underlines
    .filter((line) => !/^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test(line)) // below the head of a table
    .map((line) => line
      .replace(/^\s*(>\s*)+/, "")
      .replace(/^\s*#{1,6}\s+/, "")
      .replace(/^\s*[-*+]\s+(\[[ xX]\]\s+)?/, "")
      .replace(/^\s*\|(.*)\|\s*$/, (_, cells) => cells.split("|").map((cell) => cell.trim()).join(", ")));
  return lines.join("\n")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1") // links and images
    .replace(/<((?:https?:|mailto:)[^>\s]+)>/g, "$1")
    .replace(/(`+)(.+?)\1/g, "$2")
    .replace(/(?<!\\)(\*{1,3}|~~)(?=\S)(.+?)(?<=[^\s\\])\1/g, "$2")
    .replace(/(?<![\p{L}\p{N}_\\])(_{1,3})(?=\S)(.+?)(?<=[^\s\\])\1(?![\p{L}\p{N}_])/gu, "$2") // not in snake_case
    .replace(/\\([!-/:-@[-`{-~])/g, "$1")
    .replace(/\n{2,}/g, "\n")
    .trim();
}

// aloud has the plain words that the page shows, without Markdown.
const aloud = (text) => plainWords(withoutMarkdown(text));

const sentence = (text) => (/[.!?:;。！？]$/.test(text) ? text : `${text}.`);

// textToRead gives {text, lang} of an answer with its open questions. The questions have
// numbers, so that a person can say which one they answer.
export function textToRead({ text, questions = [] }) {
  const lang = languageOf([text, ...questions.flatMap((q) => [q.title, q.text, q.recommended])].join("\n"));
  const { question = "", recommended = "" } = languages[lang] ?? {};
  const read = questions.map((q, i) => {
    const name = [question, questions.length > 1 ? i + 1 : ""].filter(Boolean).join(" ");
    const advice = aloud(q.recommended);
    return [
      sentence((name ? `${name}: ` : "") + aloud(q.title)),
      sentence(aloud(q.text)),
      sentence(recommended ? `${recommended}: ${advice}` : advice),
    ].join(" ");
  });
  return { text: [aloud(text), ...read].filter(Boolean).join("\n"), lang };
}

// inPieces cuts a text at lines and sentences, because some browsers stop in a long one.
export function inPieces(text) {
  return text.split(/\n|(?<=[.!?]["')]?)\s+|(?<=[。！？])/).map((piece) => piece.trim()).filter((piece) => /[\p{L}\p{N}]/u.test(piece));
}

// watchSilence finds the end of what somebody says in the levels of recorder.mjs.
// ended takes a level and its time in ms, and is true once 1.5 seconds of silence followed
// speech. heard tells whether there was speech at all: silence alone ends nothing.
//
// Speech is louder than the quietest moment around it, for it has gaps between the words. A
// sound without gaps is noise, however loud it is. A noise that begins later looks like
// speech at first, so it is taken back when no gap came.
export function watchSilence() {
  const least = 0.25; // -45 dB: quieter is never speech
  const above = 0.15; // 9 dB: speech is that much louder than the quietest moment
  const around = 3000; // ms; nobody speaks that long without a gap
  const shortest = 100; // ms; a click is no speech
  const pieces = []; // {level, time, length, loud, noise}
  let first = 0; // the oldest piece of the last 3 seconds
  let spoken = 0; // ms of all loud pieces
  let over = false;

  const heard = () => spoken >= shortest;

  function mark(piece, loud) {
    if (piece.loud !== loud) spoken += loud ? piece.length : -piece.length;
    piece.loud = loud;
  }

  function ended(level, now) {
    const length = pieces.length === 0 ? 0 : Math.min(now - pieces.at(-1).time, 50);
    pieces.push({ level, time: now, length, loud: false, noise: false });
    while (pieces[first].time < now - around) first++;
    const recent = pieces.slice(first);
    const limit = Math.max(least, recent.reduce((low, piece) => Math.min(low, piece.level), 1) + above);
    const sure = now - pieces[0].time >= around; // before that a gap may still come
    const wasLoud = recent[0].loud;
    for (const piece of recent) {
      if (sure && piece.level <= limit) piece.noise = true; // also when it stops later
      mark(piece, piece.level > limit && !piece.noise);
    }
    // The beginning of the same noise may be older.
    if (wasLoud && !recent[0].loud) {
      for (let i = first - 1; i >= 0 && pieces[i].loud; i--) mark(pieces[i], false);
    }
    if (heard() && now - pieces.findLast((piece) => piece.loud).time >= silenceTime) over = true;
    return over;
  }

  return { ended, heard };
}

// What follows on each event. Other events change nothing in that state. No way leads from
// listening or writing to speaking, so the microphone is closed while Ideamill speaks.
const moves = {
  off: { on: "ready" },
  ready: { answer: "speaking", talk: "listening", off: "off" },
  speaking: { answer: "speaking", spoken: "listening", talk: "listening", key: "ready", leave: "ready", off: "off" },
  listening: { heard: "writing", leave: "ready", off: "off" },
  writing: { done: "ready", nothing: "listening", leave: "ready", off: "off" },
};

// startConversation holds the state. read starts the voice with an answer, hush stops it,
// open starts a recording and close throws it away.
export function startConversation({ read, hush, open, close }) {
  let state = "off";

  // tell returns false if the event changes nothing now.
  function tell(event, answer) {
    const before = state;
    const next = moves[before][event];
    if (!next) return false;
    state = next;
    if (before === "speaking") hush(); // also after the end, and always before open
    if (event === "off" && (before === "listening" || before === "writing")) close();
    if (next === "speaking") read(answer);
    if (next === "listening") open();
    return true;
  }

  return { tell, state: () => state };
}

const numbers = ["one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"];
const number = `\\d{1,2}|${numbers.join("|")}`;
const yes = "(?:yes|yeah|yep|ok|okay)";
const justYes = new RegExp(`^${yes}(?:,?\\s+please)?[.!]*$`, "i");
const yesToAll = new RegExp(`^${yes},?\\s+(?:to\\s+)?(?:all|everything)(?:\\s+of\\s+them)?(?:,?\\s+please)?[.!]*$`, "i");
// "Number two:" at the start or after a sentence. "Number one priority" and "number two,
// three and four" are no such start.
const start = new RegExp(`(?:^|(?<=[.!?;,]\\s+))(?:and\\s+)?(?:question\\s+)?(?:number|question)\\s+(${number})(?!,\\s*(?:and\\s+)?(?:${number})\\b)(?:\\s*[:.,;]\\s+|\\s+[-–—]\\s+|\\s+(?=(?:${yes}|no)\\b))`, "gi");

const settled = (question, said) => answerTo(question, justYes.test(said) ? question.recommended : said);

// meaningOf words a short spoken answer like the buttons of the interview do. Everything
// else, and whatever could mean several questions, stays as it was said.
export function meaningOf(spoken, questions) {
  const said = spoken.trim();
  if (questions.length === 0) return said;
  if (yesToAll.test(said)) return acceptAll(questions);
  const starts = [...said.matchAll(start)];
  if (starts[0]?.index === 0) {
    const answers = starts.map((found, i) => {
      const word = found[1].toLowerCase();
      const question = questions[(numbers.indexOf(word) + 1 || Number(word)) - 1];
      const own = said.slice(found.index + found[0].length, starts[i + 1]?.index).trim().replace(/[,;]$/, "");
      return question && own ? settled(question, own) : null;
    });
    return answers.includes(null) ? said : answers.join("\n");
  }
  if (questions.length === 1 && new RegExp(`^(?:${yes}|no)\\b`, "i").test(said)) return settled(questions[0], said);
  return said;
}
