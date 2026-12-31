// Runs in the audio thread and hands the samples of the first channel to recorder.mjs.
// It is a file of its own because the content security policy forbids scripts from a blob.
const size = 1024; // about 20 ms, so that the end of a recording loses nothing one can hear

class Recorder extends AudioWorkletProcessor {
  #block = new Float32Array(size);
  #filled = 0;

  process([input]) {
    const samples = input[0];
    if (!samples) return true; // no sound arrives yet
    for (const sample of samples) {
      this.#block[this.#filled++] = sample;
      if (this.#filled < size) continue;
      this.port.postMessage(this.#block, [this.#block.buffer]);
      this.#block = new Float32Array(size);
      this.#filled = 0;
    }
    return true;
  }
}

registerProcessor("recorder", Recorder);
