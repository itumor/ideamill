// Keeps the rules of AGENTS.md for the page. It also gives the factory a JavaScript test from the first day:
// a repo without one gets a skipped check, and a change with a skipped check is never merged by a machine.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const folder = new URL(".", import.meta.url);
const files = (ending) => readdirSync(folder, { recursive: true }).filter((n) => n.endsWith(ending) && !n.endsWith(".test.mjs"));
const text = (n) => readFileSync(new URL(n, folder), "utf8");

export const html = /\.(inner|outer)HTML\s*\+?=(?!=)|insertAdjacentHTML|document\.write/;
export const remote = /(src|href)\s*=\s*["']?(https?:)?\/\/|@import\s+(url\()?["']?(https?:)?\/\/|url\(\s*["']?(https?:)?\/\//i;

test("the patterns find what they should", () => {
  for (const bad of ["a.innerHTML = b", "a.outerHTML += b", "a.insertAdjacentHTML('x', y)"]) assert.match(bad, html);
  for (const good of ["a.textContent = b", "if (a.innerHTML === b)"]) assert.doesNotMatch(good, html);
  for (const bad of ['<script src="https://x.y/z.js">', "<link href=//x.y/z.css>", "url(https://x.y/f.woff2)"]) assert.match(bad, remote);
  for (const good of ['<script type="module" src="app.mjs">', '<link rel="stylesheet" href="/app.css">']) assert.doesNotMatch(good, remote);
});

test("text gets into the page only as text", () => {
  for (const n of files(".mjs")) assert.doesNotMatch(text(n), html, n);
});

test("scripts, styles and fonts come from this program", () => {
  for (const n of [...files("index.html"), ...files(".css")]) assert.doesNotMatch(text(n), remote, n);
});
