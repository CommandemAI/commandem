// A minimal observable value, just enough to drive React's
// useSyncExternalStore without pulling in a state-management dependency
// (docs/design-web-client.md's dependency-averse doctrine, translated: this
// app's state shape is small -- status/inbox/queue/error per screen -- and
// does not need Redux/Zustand/Jotai to stay correct). Each Signal notifies
// its subscribers only when `set` is called, so a background poll failure
// that leaves the value unchanged (the "keep stale data, only flip an
// error flag" pattern, section 3.5) never forces an unrelated re-render.

export class Signal<T> {
  private value: T;
  private listeners = new Set<() => void>();

  constructor(initial: T) {
    this.value = initial;
  }

  // `get` and `subscribe` are bound arrow-function PROPERTIES, not
  // prototype methods, because both are passed around as bare function
  // references (React's useSyncExternalStore(subscribe, getSnapshot) is
  // the main caller) -- a prototype method passed that way loses its
  // `this` binding and throws the instant it's invoked. This was a REAL
  // bug, not a hypothetical: `get` shipped as a prototype method and every
  // screen's useSyncExternalStore call threw "Cannot read properties of
  // undefined" on first render (caught by the headless-Chrome visual
  // check's console-exception capture, not by any TS type error -- `this`
  // typing doesn't catch a detached-method call here).
  get = (): T => {
    return this.value;
  };

  set(next: T): void {
    this.value = next;
    for (const listener of this.listeners) listener();
  }

  update(fn: (prev: T) => T): void {
    this.set(fn(this.value));
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };
}
