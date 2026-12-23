// Run with: node --test test/escape.test.js
// Loads web/app.js with a stub DOM and checks the markup of the node detail.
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

// An element whose textContent serialises like in a browser: quotes stay as they are.
function textElement() {
  return {
    innerHTML: '',
    set textContent(s) { this.innerHTML = String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); },
  };
}

async function renderDetail(node, config, communities) {
  const elements = {};
  let ready;
  const document = stub({
    getElementById: id => (elements[id] ||= stub({ options: [0] })),
    createElement: tag => (tag === 'div' ? textElement() : stub()),
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener: (type, fn) => { if (type === 'DOMContentLoaded') ready = fn; },
  });
  const location = { hash: '', search: '', pathname: '/', href: 'https://map.example/' };
  const window = stub({ location });
  const responses = { '/api/config': config, '/api/nodes': [node], '/api/links': [], '/api/communities': communities };
  const fetch = async url => ({ ok: true, json: async () => responses[url] ?? { ...node } });
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, '../web/app.js'), 'utf8'), {
    window, document, fetch, URL, URLSearchParams, console, localStorage: stub({ getItem: () => null }),
    L: stub(), EventSource: stub(),
  });
  await ready();
  await new Promise(setImmediate);
  await window.FFMap.selectNode(node.node_id);
  return elements['node-detail-content'].innerHTML;
}

const node = {
  node_id: 'aabbccddeeff', hostname: 'n', is_online: false, mac: 'aa:bb', community: 'c',
  model: 'x" data-injected="1', firstseen: '', lastseen: '', clients: 0,
};

test('quotes in node data cannot leave an attribute', async () => {
  const html = await renderDetail(node, { devicePictureURL: 'https://pics.example/{MODEL}.svg' }, []);
  assert.ok(html.includes('alt="x&quot; data-injected=&quot;1"'), html);
  assert.ok(!html.includes('data-injected="1'));
});

test('community links must be http(s) and are escaped', async () => {
  for (const [url, linked] of [['javascript:alert(1)', false], ['https://g.example/"x', true]]) {
    const html = await renderDetail(node, { federation: true }, [{ key: 'c', name: 'C', dashboard_url: url }]);
    assert.strictEqual(html.includes('grafana-link'), linked, url);
    assert.ok(!html.includes('example/"x'));
  }
});

test('device picture names are lower-case with hyphens', async () => {
  const cases = [
    [{ model: 'AVM FRITZ!Box 4040' }, 'avm-fritz-box-4040'],
    [{ model: 'AVM FRITZ!Box 3370 Rev. 2 (Micron NAND)' }, 'avm-fritz-box-3370-rev.-2-micron-nand'],
    [{ model: ' Ubiquiti UniFi - AP Outdoor+ ' }, 'ubiquiti-unifi-ap-outdoor'],
    [{ model: 'ignored', image_name: 'gl.inet-gl-ar150' }, 'gl.inet-gl-ar150'],
    [{ model: '../A/b?c#d%"<' }, 'a-b-c-d'],
  ];
  for (const [fields, name] of cases) {
    const html = await renderDetail({ ...node, ...fields }, { devicePictureURL: 'https://pics.example/{MODEL}.svg' }, []);
    assert.ok(html.includes(`src="https://pics.example/${name}.svg"`), `${name}: ${html}`);
  }
  const html = await renderDetail({ ...node, model: '+()' }, { devicePictureURL: 'https://pics.example/{MODEL}.svg' }, []);
  assert.ok(!html.includes('device-image'), html);
});
