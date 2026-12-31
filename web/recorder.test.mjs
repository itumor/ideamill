// Runs recorder.mjs against a small microphone and audio system written here.
import { test } from "node:test";
import assert from "node:assert/strict";
import { record } from "./recorder.mjs";

const settle = async () => { for (let i = 0; i < 5; i++) await new Promise(setImmediate); };

// newSound replaces what the browser offers for sound and keeps what was used.
function newSound({ refuse, broken, wait } = {}) {
  const sound = { tracks: [], contexts: [], nodes: [] };
  const getUserMedia = async (wanted) => {
    assert.deepEqual(wanted, { audio: true });
    if (wait) await wait;
    if (refuse) throw refuse;
    const track = { live: true, listeners: {}, stop() { this.live = false; }, addEventListener(type, listener) { this.listeners[type] = listener; } };
    sound.tracks.push(track);
    return { getTracks: () => [track] };
  };
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices: { getUserMedia } } });
  globalThis.AudioContext = class {
    sampleRate = 44100;
    open = true;
    destination = {};
    audioWorklet = { addModule: async (url) => {
      assert.match(String(url), /\/worklet\.mjs$/);
      if (broken) throw broken;
    } };
    constructor() { sound.contexts.push(this); }
    createMediaStreamSource() { return { connect() {} }; }
    async resume() {}
    async close() { this.open = false; }
  };
  globalThis.AudioWorkletNode = class {
    port = {};
    constructor() { sound.nodes.push(this); }
    connect() {}
  };
  sound.hear = (...samples) => sound.nodes.at(-1).port.onmessage({ data: Float32Array.from(samples) });
  sound.released = () => sound.tracks.every((t) => !t.live) && sound.contexts.every((c) => !c.open);
  return sound;
}

function start() {
  const seen = { started: 0, levels: [] };
  return { seen, ...record({ started: () => seen.started++, level: (value) => seen.levels.push(value) }) };
}

test("the microphone is released after a normal stop", async () => {
  const sound = newSound();
  const recording = start();
  await settle();
  assert.equal(recording.seen.started, 1);
  assert.equal(sound.released(), false);
  sound.hear(0.5, -0.5);
  sound.hear(0.25);
  recording.stop();
  assert.equal(sound.released(), true);
  sound.hear(1); // comes too late
  assert.deepEqual(await recording.done, { samples: Float32Array.of(0.5, -0.5, 0.25), sampleRate: 44100 });
});

test("the microphone is released when the recording fails", async () => {
  const broken = newSound({ broken: new Error("no worklet") });
  await assert.rejects(start().done, /no worklet/);
  assert.equal(broken.tracks.length, 1);
  assert.equal(broken.released(), true);

  const sound = newSound();
  const recording = start();
  await settle();
  sound.nodes[0].onprocessorerror();
  await assert.rejects(recording.done, /stopped working/);
  assert.equal(sound.released(), true);
});

test("a recording stops after 5 minutes and releases the microphone", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const sound = newSound();
  const recording = start();
  await settle();
  sound.hear(0.5);
  t.mock.timers.tick(5 * 60 * 1000 - 1);
  assert.equal(sound.released(), false);
  t.mock.timers.tick(1);
  assert.equal(sound.released(), true);
  assert.equal((await recording.done).samples.length, 1);
});

test("a cancelled recording releases the microphone, also one that is allowed later", async () => {
  const sound = newSound();
  const recording = start();
  await settle();
  recording.cancel();
  assert.equal(sound.released(), true);
  assert.equal(await recording.done, null);

  let allow;
  const late = newSound({ wait: new Promise((resolve) => { allow = resolve; }) });
  const early = start();
  early.cancel();
  allow();
  await settle();
  assert.equal(late.tracks.length, 1);
  assert.equal(late.released(), true);
  assert.equal(early.seen.started, 0);
});

test("an unplugged microphone keeps what was said", async () => {
  const sound = newSound();
  const recording = start();
  await settle();
  sound.hear(0.5);
  sound.tracks[0].listeners.ended();
  assert.equal((await recording.done).samples.length, 1);
  assert.equal(sound.released(), true);
});

test("a refused microphone gives the error of the browser", async () => {
  const refuse = new DOMException("no", "NotAllowedError");
  newSound({ refuse });
  await assert.rejects(start().done, refuse);
});

test("the level goes from 0 for silence to 1 for the loudest sound", async () => {
  const sound = newSound();
  const recording = start();
  await settle();
  for (const value of [0, 0.01, 0.1, 1]) sound.hear(value, -value);
  recording.cancel();
  const [silence, low, high, full] = recording.seen.levels;
  assert.equal(silence, 0);
  assert.ok(low > 0 && low < high && high < 1);
  assert.equal(full, 1);
});

test("the worklet hands over all samples in order", async () => {
  const messages = [];
  let Recorder;
  globalThis.AudioWorkletProcessor = class { port = { postMessage: (data) => messages.push(...data) }; };
  globalThis.registerProcessor = (name, made) => {
    assert.equal(name, "recorder");
    Recorder = made;
  };
  await import("./worklet.mjs");
  const recorder = new Recorder();
  assert.equal(recorder.process([[]]), true, "it waits for the sound");
  for (let i = 0; i < 16; i++) assert.equal(recorder.process([[Float32Array.from({ length: 128 }, (_, k) => i * 128 + k)]]), true);
  assert.deepEqual(messages, Array.from({ length: 2048 }, (_, i) => i));
});
