import { createRelay } from "./relay.js";

const relay = createRelay();

export default {
  fetch(request, env) {
    return relay.fetch(request, env);
  },
};
