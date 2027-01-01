// The front door: an address without a hash leads to Quick start. index.html loads this module before app.mjs, so that
// app.mjs never sees the empty hash, neither at the start nor later. "#/" stays the step by step way.
import { quickHash } from "./quick.mjs";

// openDoor replaces the address, so that the way back does not stop at the one without a hash.
function openDoor() {
  if (location.hash === "") history.replaceState(null, "", quickHash());
}

window.addEventListener("hashchange", openDoor);
openDoor();
