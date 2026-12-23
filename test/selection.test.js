// Run with: node --test test/selection.test.js
// Loads web/app.js with a stub DOM and Leaflet and checks what selecting a node does.
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// Accepts every property access and call, for the parts of the page not under test.
function stub(own = {}) {
  return new Proxy(function () {}, {
    get(_, key) {
      if (key in own) return own[key];
      if (key === 'then') return undefined;
      if (key === Symbol.toPrimitive) return () => '';
      return (own[key] = stub());
    },
    set(_, key, value) { own[key] = value; return true; },
    apply: () => stub(),
    construct: () => stub(),
  });
}

const node = (id, extra) => ({
  node_id: id, hostname: 'host-' + id, is_online: false, lat: 48, lng: 11,
  firstseen: '', lastseen: '', clients: 0, ...extra,
});

// For esc(): an element whose textContent serialises like in a browser.
const textElement = () => ({
  innerHTML: '',
  set textContent(t) { this.innerHTML = String(t).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); },
});

// The page with two neighbouring nodes. Node details stay pending until the test answers them.
async function loadPage() {
  const elements = {}, views = [], lines = [], pending = {}, listeners = {};
  let ready;
  const document = stub({
    getElementById: id => (elements[id] ||= stub({ options: [0] })),
    createElement: tag => (tag === 'div' ? textElement() : stub()),
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener: (type, fn) => { if (type === 'DOMContentLoaded') ready = fn; },
  });
  const location = { hash: '', search: '', pathname: '/' };
  const window = stub({ location, addEventListener: (type, fn) => { listeners[type] = fn; } });
  const responses = {
    '/api/config': {},
    '/api/nodes': [node('a', { neighbours: ['b'] }), node('b', { lat: 48.001 })],
    '/api/links': [],
  };
  let requests = 0;
  const fetch = async url => {
    if (url in responses) return { ok: true, json: async () => responses[url] };
    requests++;
    return new Promise(resolve => {
      pending[url.split('/').pop()] = (ok = true) => resolve({ ok, status: ok ? 200 : 500, json: async () => node(url.split('/').pop(), { mac: 'detail-' + url.split('/').pop() }) });
    });
  };
  const map = stub({ getZoom: () => 6 });
  map.setView = (center, zoom) => { views.push({ center: [...center], zoom }); return map; };
  const L = stub({ map: () => map, polyline: (_, options) => { lines.push(options); return stub(); } });
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../web/app.js'), 'utf8'), {
    window, document, fetch, URL, URLSearchParams, console: stub(), localStorage: stub({ getItem: () => null }),
    L, EventSource: stub(),
  });
  await ready();
  views.length = 0;
  const content = () => elements['node-detail-content'].innerHTML;
  const answer = async (id, ok) => { pending[id](ok); await new Promise(setImmediate); };
  return { select: window.FFMap.selectNode, listeners, views, lines, content, answer, requests: () => requests };
}

test('zooms and opens the panel before the details arrive', async () => {
  const page = await loadPage();
  page.select('a');
  assert.deepStrictEqual(page.views, [{ center: [48, 11], zoom: 15 }]);
  assert.ok(page.content().includes('<h2>'), page.content());
  assert.ok(page.content().includes('Loading details'));
  await page.answer('a');
  assert.ok(page.content().includes('detail-a'));
});

test('failed details leave a readable panel', async () => {
  const page = await loadPage();
  page.select('a');
  await page.answer('a', false);
  assert.ok(page.content().includes('Could not load the details'), page.content());
});

test('the answer for an earlier click does not replace a later one', async () => {
  const page = await loadPage();
  page.select('a');
  page.select('b');
  await page.answer('b');
  await page.answer('a');
  assert.ok(page.content().includes('detail-b') && !page.content().includes('detail-a'), page.content());
});

test('the hash set by a click does not select the node twice', async () => {
  const page = await loadPage();
  page.select('a');
  page.listeners.hashchange();
  assert.strictEqual(page.requests(), 1);
});

test('link lines do not take clicks away from the neighbour markers', async () => {
  const page = await loadPage();
  page.select('a');
  assert.deepStrictEqual(page.lines.map(l => l.interactive), [false]);
});
