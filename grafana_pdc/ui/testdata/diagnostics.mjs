import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';

const source = await readFile(new URL('../static/app.js', import.meta.url), 'utf8');
const flush = () => new Promise(resolve => setImmediate(resolve));

class Element {
  constructor() {
    this.children = [];
    this.textContent = '';
    this.attrs = new Map();
    this.listeners = new Map();
    this.disabled = false;
  }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.children = children; }
  get childElementCount() { return this.children.length; }
  setAttribute(name, value) { this.attrs.set(name, String(value)); }
  getAttribute(name) { return this.attrs.has(name) ? this.attrs.get(name) : null; }
  removeAttribute(name) { this.attrs.delete(name); }
  addEventListener(type, fn) { this.listeners.set(type, fn); }
  async click() {
    const fn = this.listeners.get('click');
    if (fn) return await fn();
  }
  get text() { return [this.textContent, ...this.children.map(child => child.text)].join(' '); }
}

function loadApp(fetchImpl) {
  const elements = Object.fromEntries(
    ['agent', 'identity', 'egress', 'endpoints', 'checked', 'refresh', 'live-status'].map(id => [id, new Element()]),
  );
  const context = vm.createContext({
    document: { getElementById: id => elements[id], createElement: () => new Element() },
    fetch: (...args) => fetchImpl(...args),
  });
  vm.runInContext(source, context);
  return { elements, context };
}

let fetchImpl = async () => ({
  ok: true,
  json: async () => ({
    options_available: false,
    agent_responding: true,
    options: {},
    endpoints: [],
    checked_at: '2026-01-01T12:00:00Z',
  }),
});

const { elements } = loadApp((...args) => fetchImpl(...args));
await flush();
assert.match(elements.endpoints.text, /unknown/i);
assert.doesNotMatch(elements.endpoints.text, /every destination.*permitted/i);
assert.match(elements.identity.text, /unavailable/i);
assert.match(elements.agent.text, /Agent is responding/);
assert.equal(elements['live-status'].textContent, '');

let resolveFetch;
fetchImpl = () => new Promise(resolve => { resolveFetch = resolve; });
const refreshPromise = elements.refresh.click();
assert.equal(elements.refresh.disabled, false);
assert.equal(elements.refresh.getAttribute('aria-disabled'), 'true');
resolveFetch({
  ok: true,
  json: async () => ({
    options_available: true,
    agent_responding: true,
    options: {},
    endpoints: [],
    checked_at: '2026-01-01T12:01:00Z',
  }),
});
await refreshPromise;
assert.equal(elements.refresh.getAttribute('aria-disabled'), null);
assert.match(elements.endpoints.text, /every destination.*permitted/i);
assert.match(elements['live-status'].textContent, /Agent is responding/);
assert.ok(elements['live-status'].textContent.includes(elements.checked.textContent));

fetchImpl = async () => ({
  ok: true,
  json: async () => ({
    options_available: true,
    agent_responding: false,
    options: {},
    egress: {
      signing_api: { endpoint: 'signer.invalid:443', reachable: true, detail: 'TCP connection succeeded' },
      ssh_gateway: { endpoint: 'gateway.invalid:22', reachable: false, detail: 'hostname does not resolve' },
    },
    endpoints: [
      { endpoint: 'db.invalid:443', reachable: false, detail: 'not tested; diagnostic time budget exhausted' },
      { endpoint: 'missing.invalid:443', reachable: false, detail: 'hostname does not resolve' },
    ],
    checked_at: '2026-01-01T12:02:00Z',
  }),
});
await elements.refresh.click();
assert.match(elements.egress.text, /signer\.invalid:443 Reachable/);
assert.match(elements.egress.text, /gateway\.invalid:22 Not reachable/);
assert.equal(elements.egress.children[1].children[2].textContent, elements.endpoints.children[1].children[2].textContent);
assert.match(elements.endpoints.text, /Not tested/);
assert.match(elements['live-status'].textContent, /Agent is not responding/);
assert.ok(elements['live-status'].textContent.includes(elements.checked.textContent));

fetchImpl = async () => ({ ok: false, status: 502 });
await elements.refresh.click();
assert.equal(elements['live-status'].textContent, 'Could not read status');
assert.match(elements.agent.textContent, /Could not read status: HTTP 502/);
assert.match(elements.identity.text, /Unavailable/);
assert.match(elements.endpoints.text, /Reachability is unknown/);
assert.match(elements.egress.text, /Reachability is unknown/);
assert.doesNotMatch(elements.egress.text, /signer\.invalid|gateway\.invalid/);

const failedLoad = loadApp(async () => { throw new Error('network down'); });
await flush();
assert.equal(failedLoad.elements['live-status'].textContent, 'Could not read status');
assert.match(failedLoad.elements.agent.textContent, /Could not read status: network down/);
