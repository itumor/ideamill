// Runs words.mjs against a small document and server written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

let loads = 0;

// sentence loads the module as the page does and returns what it writes.
async function sentence(fetch, pathname = "/") {
  const words = { textContent: "" };
  const document = { getElementById: (id) => (id === "words" ? words : null) };
  Object.assign(globalThis, { document, fetch, location: { pathname } });
  await import(`./words.mjs?load=${++loads}`);
  return words.textContent;
}

const answers = (status, body) => async (url, { method }) => {
  assert.equal(`${method} ${url}`, "GET api/health");
  return { ok: status < 400, status, json: async () => body };
};

test("the page has a place for the sentence", () => {
  const html = readFileSync(new URL("index.html", import.meta.url), "utf8");
  assert.match(html, /<p id="words"[^>]*><\/p>/);
  assert.match(html, /<script type="module" src="words.mjs"><\/script>/);
});

test("the words stay on this machine", async () => {
  assert.match(await sentence(answers(200, { ok: true, llm: "openai" })), /stay on this machine/);
});

test("the page names who gets the words", async () => {
  const text = await sentence(answers(200, { ok: true, llm: "openai", llm_sends_to: "llm.example" }));
  assert.match(text, /go to llm\.example/);
  assert.doesNotMatch(text, /stay/);
});

test("a failed call never says that the words stay", async () => {
  for (const [fetch, pathname] of [
    [async () => { throw new TypeError("Failed to fetch"); }],
    [answers(500, { error: "broken" })],
    [answers(200, null)],
    [async () => ({ ok: true, status: 200, json: async () => { throw new SyntaxError("no JSON"); } })],
    [() => assert.fail("the bare file calls nothing"), "/web/index.html"],
  ]) {
    const text = await sentence(fetch, pathname);
    assert.match(text, /not known/);
    assert.doesNotMatch(text, /stay/);
  }
});
