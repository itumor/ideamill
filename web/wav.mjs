// Turns samples into a WAV file with 16 kHz, mono and 16 bit, as whisper.cpp wants it.

const target = 16000;
const headerSize = 44;
const crossings = 8; // length of the filter on each side; more is sharper and slower

// toWav returns the bytes of the file. samples are numbers from -1 to 1; louder ones are cut off.
export function toWav(samples, sampleRate) {
  const sound = resample(samples, sampleRate);
  const bytes = new Uint8Array(headerSize + sound.length * 2);
  const view = new DataView(bytes.buffer);
  const tag = (at, text) => { for (let i = 0; i < text.length; i++) bytes[at + i] = text.charCodeAt(i); };
  tag(0, "RIFF");
  view.setUint32(4, bytes.length - 8, true);
  tag(8, "WAVE");
  tag(12, "fmt ");
  view.setUint32(16, 16, true); // size of this part
  view.setUint16(20, 1, true); // PCM
  view.setUint16(22, 1, true); // mono
  view.setUint32(24, target, true);
  view.setUint32(28, target * 2, true); // bytes for each second
  view.setUint16(32, 2, true); // bytes for each sample
  view.setUint16(34, 16, true); // bits for each sample
  tag(36, "data");
  view.setUint32(40, sound.length * 2, true);
  for (let i = 0; i < sound.length; i++) {
    // Without the limits a loud sample would flip over to the other sign.
    const value = Math.max(-1, Math.min(1, sound[i]));
    view.setInt16(headerSize + i * 2, Math.round(value * 32767), true);
  }
  return bytes;
}

// resample filters out what 16 kHz cannot hold, because it would come back as a wrong tone.
function resample(samples, rate) {
  if (rate === target) return samples;
  const divisor = gcd(rate, target);
  const step = rate / divisor;
  const phases = target / divisor; // so many places between two samples occur
  const cutoff = Math.min(1, target / rate);
  const reach = Math.ceil(crossings / cutoff);
  const filters = Array.from({ length: phases }, (_, phase) => makeFilter(phase / phases, cutoff, reach));
  const out = new Float32Array(Math.round((samples.length * target) / rate));
  for (let i = 0; i < out.length; i++) {
    const filter = filters[(i * step) % phases];
    const first = Math.floor((i * step) / phases) - reach + 1;
    const end = Math.min(filter.length, samples.length - first);
    let sum = 0;
    for (let k = Math.max(0, -first); k < end; k++) sum += samples[first + k] * filter[k];
    out[i] = sum;
  }
  return out;
}

// makeFilter returns the weights of the samples around a place: a sinc under a Hann window.
function makeFilter(fraction, cutoff, reach) {
  const weights = Float64Array.from({ length: 2 * reach }, (_, k) => {
    const distance = k - reach + 1 - fraction;
    const x = Math.PI * distance * cutoff;
    return (x === 0 ? 1 : Math.sin(x) / x) * (0.5 + 0.5 * Math.cos((Math.PI * distance) / reach));
  });
  const sum = weights.reduce((a, b) => a + b);
  return weights.map((weight) => weight / sum);
}

const gcd = (a, b) => (b === 0 ? a : gcd(b, a % b));
