import "@testing-library/jest-dom/vitest";

class EventSourceMock {
  url: string;
  init: unknown;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  constructor(url: string, init?: unknown) {
    this.url = url;
    this.init = init;
  }
  close() {}
}

globalThis.EventSource = EventSourceMock as unknown as typeof EventSource;
