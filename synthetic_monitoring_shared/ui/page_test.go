package main

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// Exercise the actual embedded renderer with its browser DOM boundary replaced
// by a minimal fixture. Nulls must not be formatted as zero or disconnected.
func TestPageRendersUnknownMeasurements(t *testing.T) {
	script := strings.Split(strings.Split(page, "<script>")[1], "</script>")[0]
	fixture := `
const assert = require('node:assert/strict');
class Element {
 constructor(){this.children=[];this.textContent='';}
 replaceChildren(...children){this.children=children;}
 append(...children){this.children.push(...children);}
 setAttribute(){}
 removeAttribute(){}
 addEventListener(){}
}
const elements=new Map();
global.document={getElementById:id=>{if(!elements.has(id))elements.set(id,new Element());return elements.get(id)},createElement:()=>new Element(),createTextNode:text=>({textContent:text})};
global.fetch=()=>new Promise(()=>{});
` + script + `
const response={agent_responding:true,endpoint:{},options:{},diagnostics:{connected:null,pushes:0,checks:[{type:'HTTP',running:0,executions:null,errors:null}]},checked_at:'2026-01-01T00:00:00Z'};
render(response);
assert.equal(elements.get('cloud').textContent,'Cloud state unknown');
assert.equal(elements.get('config').children[1].textContent,'Unknown');
assert.equal(elements.get('config').children[3].textContent,'Unknown');
assert.equal(elements.get('totals').children[0].children[0].textContent,'Unknown');
assert.equal(elements.get('totals').children[1].children[0].textContent,'0');
assert.equal(elements.get('checks').children[0].children[1].textContent,'0');
assert.equal(elements.get('checks').children[0].children[2].textContent,'Unknown');
response.diagnostics.connected=false;render(response);
assert.equal(elements.get('cloud').textContent,'Not connected to Grafana Cloud');
response.diagnostics.connected=true;render(response);
assert.equal(elements.get('cloud').textContent,'Connected to Grafana Cloud');
`
	command := exec.Command("node")
	command.Stdin = strings.NewReader(fixture)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("renderer: %v\n%s", err, output)
	}
}

func TestPageAnnouncesRefreshAndErrors(t *testing.T) {
	script := strings.Split(strings.Split(page, "<script>")[1], "</script>")[0]
	fixture := `
const assert = require('node:assert/strict');
const vm = require('node:vm');
const script = ` + strconv.Quote(script) + `;
const flush = () => new Promise(resolve => setImmediate(resolve));
class Element {
  constructor() {
    this.children = [];
    this.textContent = '';
    this.attrs = new Map();
    this.listeners = new Map();
    this.disabled = false;
  }
  replaceChildren(...children) { this.children = children; }
  append(...children) { this.children.push(...children); }
  setAttribute(name, value) { this.attrs.set(name, String(value)); }
  getAttribute(name) { return this.attrs.has(name) ? this.attrs.get(name) : null; }
  removeAttribute(name) { this.attrs.delete(name); }
  addEventListener(type, fn) { this.listeners.set(type, fn); }
  async click() {
    const fn = this.listeners.get('click');
    if (fn) return await fn();
  }
}
function loadPage(fetchImpl) {
  const elements = new Map(
    ['agent', 'cloud', 'endpoint', 'config', 'totals', 'checks', 'checked', 'refresh', 'live-status']
      .map(id => [id, new Element()]),
  );
  const context = vm.createContext({
    document: {
      getElementById: id => {
        if (!elements.has(id)) elements.set(id, new Element());
        return elements.get(id);
      },
      createElement: () => new Element(),
      createTextNode: text => ({ textContent: text }),
    },
    fetch: (...args) => fetchImpl(...args),
  });
  vm.runInContext(script, context);
  return { elements };
}
(async () => {
  let fetchImpl = async () => ({
    ok: true,
    json: async () => ({
      agent_responding: true,
      endpoint: { reachable: true },
      options: {},
      diagnostics: { connected: true, checks: [] },
      checked_at: '2026-01-01T12:00:00Z',
    }),
  });
  const { elements } = loadPage((...args) => fetchImpl(...args));
  await flush();
  assert.equal(elements.get('agent').textContent, 'Agent is responding');
  assert.equal(elements.get('live-status').textContent, '');

  let resolveFetch;
  fetchImpl = () => new Promise(resolve => { resolveFetch = resolve; });
  const refreshPromise = elements.get('refresh').click();
  assert.equal(elements.get('refresh').disabled, false);
  assert.equal(elements.get('refresh').getAttribute('aria-disabled'), 'true');
  resolveFetch({
    ok: true,
    json: async () => ({
      agent_responding: true,
      endpoint: { reachable: true },
      options: {},
      diagnostics: { connected: true, checks: [] },
      checked_at: '2026-01-01T12:01:00Z',
    }),
  });
  await refreshPromise;
  assert.equal(elements.get('refresh').getAttribute('aria-disabled'), null);
  assert.match(elements.get('live-status').textContent, /Agent is responding/);
  assert.ok(elements.get('live-status').textContent.includes(elements.get('checked').textContent));

  fetchImpl = async () => ({
    ok: true,
    json: async () => ({
      agent_responding: false,
      endpoint: { reachable: false, detail: 'refused' },
      options: {},
      diagnostics: { connected: false, checks: [] },
      checked_at: '2026-01-01T12:02:00Z',
    }),
  });
  await elements.get('refresh').click();
  assert.match(elements.get('live-status').textContent, /Agent metrics are unavailable/);
  assert.ok(elements.get('live-status').textContent.includes(elements.get('checked').textContent));

  fetchImpl = async () => ({ ok: false, status: 503 });
  await elements.get('refresh').click();
  assert.equal(elements.get('live-status').textContent, 'Could not read status');
  assert.match(elements.get('agent').textContent, /Could not read status: HTTP 503/);
  assert.equal(elements.get('cloud').textContent, 'Cloud state unknown');
  assert.equal(elements.get('endpoint').textContent, 'Endpoint reachability unknown');

  const failedLoad = loadPage(async () => { throw new Error('offline'); });
  await flush();
  assert.equal(failedLoad.elements.get('live-status').textContent, 'Could not read status');
  assert.match(failedLoad.elements.get('agent').textContent, /Could not read status: offline/);
})().catch(err => { console.error(err); process.exit(1); });
`
	command := exec.Command("node")
	command.Stdin = strings.NewReader(fixture)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("renderer announcements: %v\n%s", err, output)
	}
}
