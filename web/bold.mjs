// Words between two pairs of stars stand in bold. Models write them so. Nothing else of Markdown is read, and a text gets
// into the page only as text, so "<b>" in it stays these letters.

// On one line, without a space or another star at the inner side of the stars.
const marked = /(?<!\*)\*\*(?![\s*])(.+?)(?<![\s*])\*\*(?!\*)/g;

// boldParts cuts a text into {text, bold}, without the stars.
export function boldParts(text) {
  const parts = [];
  let at = 0;
  for (const found of text.matchAll(marked)) {
    if (found.index > at) parts.push({ text: text.slice(at, found.index), bold: false });
    parts.push({ text: found[1], bold: true });
    at = found.index + found[0].length;
  }
  if (at < text.length) parts.push({ text: text.slice(at), bold: false });
  return parts;
}

// withoutStars is the same text for a name, a voice and a live region.
export const withoutStars = (text) => boldParts(text).map((part) => part.text).join("");

// writeBold puts the text into the element, which stays as it is if it says that already: or a screen reader says it again.
export function writeBold(element, text) {
  if (element.textContent === withoutStars(text)) return element;
  const parts = boldParts(text);
  if (!parts.some(({ bold }) => bold)) {
    element.textContent = text;
    return element;
  }
  element.replaceChildren(...parts.map((part) => {
    if (!part.bold) return part.text;
    const strong = document.createElement("strong");
    strong.textContent = part.text;
    return strong;
  }));
  return element;
}

export function makeBold(tag, text = "", className = "") {
  const element = document.createElement(tag);
  if (text) writeBold(element, text);
  if (className) element.className = className;
  return element;
}
