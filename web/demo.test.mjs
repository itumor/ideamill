// Runs words.mjs as the page of "ideamill demo" does.
import { test } from "node:test";
import assert from "node:assert/strict";

let loads = 0;

async function load(health) {
  const words = { textContent: "" };
  const listeners = {};
  const document = {
    getElementById: (id) => (id === "words" ? words : null),
    addEventListener: (kind, listener) => { listeners[kind] = listener; },
  };
  const location = new URL("http://127.0.0.1:8480/#/s/0123456789abcdef");
  const fetch = async () => ({ ok: true, status: 200, json: async () => health });
  Object.assign(globalThis, { document, location, fetch });
  await import(`./words.mjs?demo=${++loads}`);
  return { words, listeners };
}

// click returns whether the browser would follow the link.
function click(listener, href) {
  let followed = true;
  const link = href && { href };
  listener({ target: { closest: () => link }, preventDefault: () => { followed = false; } });
  return followed;
}

test("the page says that it is a demo", async () => {
  const { words } = await load({ ok: true, llm: "fake", demo: true });
  assert.match(words.textContent, /This is a demo/);
  assert.match(words.textContent, /stay on this machine/);
});

test("without the field it is no demo, and every link works", async () => {
  const { words, listeners } = await load({ ok: true, llm: "fake" });
  assert.doesNotMatch(words.textContent, /demo/);
  assert.deepEqual(listeners, {});
});

test("the demo opens no link to another host", async () => {
  const { words, listeners } = await load({ ok: true, llm: "fake", demo: true });
  for (const kind of ["click", "auxclick"]) {
    assert.equal(click(listeners[kind], "https://github.com/demo/garden/issues/2"), false);
    assert.match(words.textContent, /demo.*github\.com was not opened/);
    assert.equal(click(listeners[kind], "http://127.0.0.1:9/"), false, "another port is another server");
    assert.equal(click(listeners[kind], "http://127.0.0.1:8480/#/backlog"), true);
    assert.equal(click(listeners[kind], null), true, "a click beside a link");
  }
});
