// Records from the microphone. Nothing here touches the page.

export const maxMinutes = 5;

// record asks for the microphone and records until stop, cancel or the time limit.
// started is called when the sound arrives, level with a number from 0 to 1 for each piece.
// done gives {samples, sampleRate}, or null after cancel. It fails if the microphone does.
// The microphone is released before done ends, whatever the reason.
export function record({ started, level }) {
  const pieces = [];
  let stream = null;
  let context = null;
  let timer;
  let over = false;
  let resolve;
  let reject;
  const done = new Promise((yes, no) => { resolve = yes; reject = no; });

  function release() {
    clearTimeout(timer);
    for (const track of stream?.getTracks() ?? []) track.stop();
    context?.close().catch(() => {}); // it was closed already
  }

  function end(settle) {
    if (over) return;
    over = true;
    release();
    settle();
  }

  const stop = () => end(() => resolve({ samples: join(pieces), sampleRate: context?.sampleRate ?? 48000 }));
  const cancel = () => end(() => resolve(null));
  const fail = (error) => end(() => reject(error));

  async function open() {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    if (over) return release(); // the person allowed it after the end
    context = new AudioContext();
    await context.audioWorklet.addModule(new URL("worklet.mjs", import.meta.url));
    if (over) return;
    const node = new AudioWorkletNode(context, "recorder");
    node.port.onmessage = ({ data }) => {
      if (over) return;
      pieces.push(data);
      level(loudness(data));
    };
    node.onprocessorerror = () => fail(new Error("The recorder stopped working."));
    // An unplugged microphone ends the recording and keeps what was said.
    for (const track of stream.getTracks()) track.addEventListener("ended", stop);
    context.createMediaStreamSource(stream).connect(node);
    node.connect(context.destination); // silent, but some browsers run only what leads there
    context.resume().catch(() => {}); // it was closed meanwhile
    timer = setTimeout(stop, maxMinutes * 60 * 1000);
    started();
  }

  open().catch(fail);
  return { done, stop, cancel };
}

function join(pieces) {
  const all = new Float32Array(pieces.reduce((sum, piece) => sum + piece.length, 0));
  let at = 0;
  for (const piece of pieces) {
    all.set(piece, at);
    at += piece.length;
  }
  return all;
}

// loudness puts -60 dB at 0 and full scale at 1, because ears do not hear in a straight line.
function loudness(samples) {
  const power = samples.reduce((sum, sample) => sum + sample * sample, 0) / samples.length;
  return Math.max(0, Math.min(1, 1 + (10 * Math.log10(power)) / 60));
}
