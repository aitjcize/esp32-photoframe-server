// Browser APIs jsdom lacks that Vuetify's overlays, menus and display
// helpers reach for.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
class IntersectionObserverStub {
  readonly root = null;
  readonly rootMargin = '';
  readonly thresholds = [];
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return [];
  }
}

const g = globalThis as any;
g.ResizeObserver ??= ResizeObserverStub;
g.IntersectionObserver ??= IntersectionObserverStub;
if (typeof window !== 'undefined') {
  window.scrollTo ??= () => {};
  // Overlays position themselves against the visual viewport.
  g.visualViewport ??= Object.assign(new EventTarget(), {
    width: 1024,
    height: 768,
    offsetLeft: 0,
    offsetTop: 0,
    pageLeft: 0,
    pageTop: 0,
    scale: 1,
  });
  Element.prototype.scrollIntoView ??= function () {};
}

// jsdom cannot navigate; the 401 handler's redirect to the login page (and
// the OAuth redirects) would otherwise print a stack trace per test.
const consoleError = console.error;
console.error = (...args: unknown[]) => {
  const first = args[0] as { message?: string } | string | undefined;
  const text = typeof first === 'string' ? first : first?.message || '';
  if (text.includes('Not implemented: navigation')) return;
  consoleError(...args);
};
