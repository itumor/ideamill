import { test } from "node:test";
import assert from "node:assert/strict";
import { toWav } from "./wav.mjs";

const viewOf = (bytes) => new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
const soundOf = (bytes) => {
  const view = viewOf(bytes);
  return Array.from({ length: (bytes.length - 44) / 2 }, (_, i) => view.getInt16(44 + i * 2, true));
};
const tone = (hertz, rate, seconds = 1) => Float32Array.from({ length: rate * seconds }, (_, i) => 0.5 * Math.sin((2 * Math.PI * hertz * i) / rate));
const inner = (sound) => sound.slice(100, -100); // without the start and the end, where the filter meets silence
const loudest = (sound) => inner(sound).reduce((most, v) => Math.max(most, Math.abs(v)), 0);

test("the header says 16 kHz, mono and 16 bit", () => {
  const bytes = toWav(new Float32Array(1600), 16000);
  const view = viewOf(bytes);
  const tag = (at) => String.fromCharCode(...bytes.subarray(at, at + 4));
  assert.deepEqual([tag(0), tag(8), tag(12), tag(36)], ["RIFF", "WAVE", "fmt ", "data"]);
  assert.equal(view.getUint32(4, true), bytes.length - 8);
  assert.equal(view.getUint32(16, true), 16);
  assert.equal(view.getUint16(20, true), 1, "PCM");
  assert.equal(view.getUint16(22, true), 1, "mono");
  assert.equal(view.getUint32(24, true), 16000);
  assert.equal(view.getUint32(28, true), 32000);
  assert.equal(view.getUint16(32, true), 2);
  assert.equal(view.getUint16(34, true), 16);
  assert.equal(view.getUint32(40, true), 3200);
});

test("the length fits the time", () => {
  for (const [count, rate, want] of [[0, 48000, 0], [48000, 48000, 16000], [44100, 44100, 16000], [16000, 16000, 16000], [8000, 8000, 16000], [22050, 44100, 8000]]) {
    assert.equal(toWav(new Float32Array(count), rate).length, 44 + want * 2, `${count} samples at ${rate}`);
  }
});

test("16 kHz stays as it is", () => {
  assert.deepEqual(soundOf(toWav(Float32Array.of(0, 0.5, -0.5, 1, -1), 16000)), [0, 16384, -16383, 32767, -32767]);
});

test("a tone keeps its height and loudness from 48 and 44.1 kHz", () => {
  for (const rate of [48000, 44100]) {
    const sound = inner(soundOf(toWav(tone(1000, rate), rate)));
    const want = inner(soundOf(toWav(tone(1000, 16000), 16000)));
    sound.forEach((value, i) => assert.ok(Math.abs(value - want[i]) < 200, `${rate}: sample ${i} is ${value}, not ${want[i]}`));
  }
});

test("a tone that 16 kHz cannot hold does not come back as another one", () => {
  for (const rate of [48000, 44100]) {
    assert.ok(loudest(soundOf(toWav(tone(12000, rate), rate))) < 200, `from ${rate}`);
  }
});

test("loud samples do not flip over", () => {
  for (const rate of [48000, 44100, 16000]) {
    for (const loud of [1, 1.5, 100, -1, -1.5, -100]) {
      const sound = inner(soundOf(toWav(new Float32Array(rate / 10).fill(loud), rate)));
      assert.ok(sound.every((value) => value * Math.sign(loud) > 32700), `${loud} at ${rate}`);
    }
  }
});
