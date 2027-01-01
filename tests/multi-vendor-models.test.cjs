const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const html = fs.readFileSync(path.join(__dirname, '../internal/bridge/ui/index.html'), 'utf8');
function section(start, end) {
  const from = html.indexOf(start);
  const to = html.indexOf(end, from);
  assert.ok(from >= 0 && to > from, `missing UI section: ${start}`);
  return html.slice(from, to);
}

const keyDeclaration = html.match(/^    const modelKey = .+;$/m);
const testKeyDeclaration = html.match(/^    const modelTestKey = .+;$/m);
assert.ok(keyDeclaration && testKeyDeclaration, 'missing model key declarations');

const code = [
  keyDeclaration[0],
  testKeyDeclaration[0],
  section('    function renderModelRows()', '    function syncModelTestCredentials()'),
  section('    function candidateChanges(', '    const CREDENTIAL_PAGE_SIZE ='),
].join('\n');

function createView({ models, credentials, vendors, selectedCredential = '' }) {
  const nodes = new Map();
  const node = (id) => {
    if (!nodes.has(id)) nodes.set(id, { value: '', innerHTML: '', disabled: false });
    return nodes.get(id);
  };
  node('modelTestCredential').value = selectedCredential;
  const state = {
    models,
    vendors,
    candidateSnapshot: structuredClone(models),
    modelCandidates: [],
    selectedCandidates: new Set(),
    candidateBusy: false,
  };
  const context = vm.createContext({
    state,
    credentialView: { items: credentials },
    credentialQuotaPaused: (item) => !!item.quota_paused,
    $: node,
    modelTestResults: new Map(),
    reasoningMappingRevision: 0,
    reasoningMappingBusy: false,
    shown: (value) => value,
    esc: (value) => String(value ?? ''),
    buttonIcon: () => '',
    setButtonLabel() {},
    modelTestHTML: () => '',
  });
  vm.runInContext(code, context);
  return { context, state, node };
}

test('same client alias across different vendors is shared rather than conflicting', () => {
  const view = createView({
    models: [{ id: 'glm-5', upstream_id: 'opencode-go/glm-5' }],
    credentials: [],
    vendors: [{ id: 'opencode-go', name: 'OpenCode Go' }, { id: 'commandcode', name: 'CommandCode' }],
  });
  const otherVendor = { id: 'glm-5', upstream_id: 'commandcode/zai/glm-5' };
  const sameVendorConflict = { id: 'glm-5', upstream_id: 'opencode-go/glm-5-turbo' };

  assert.equal(view.context.candidateConflict(otherVendor), false);
  assert.equal(view.context.candidateShared(otherVendor), true);
  assert.equal(view.context.candidateConflict(sameVendorConflict), true);
  assert.equal(view.context.candidateShared(sameVendorConflict), false);

  view.state.modelCandidates = [otherVendor, sameVendorConflict];
  view.context.renderCandidateList();
  const listHTML = view.node('candidateList').innerHTML;
  assert.ok(listHTML.includes('与其他厂商共享名称'));
  assert.ok(listHTML.includes('同厂商已有同名映射'));
});

test('renderModelRows shows multi-vendor shared badge, priority credential chain, and guards mismatched test credential', () => {
  const view = createView({
    models: [
      { id: 'glm-5', upstream_id: 'opencode-go/glm-5' },
      { id: 'glm-5', upstream_id: 'commandcode/zai/glm-5' },
    ],
    credentials: [
      { id: 'oc-low', label: 'OC备号', vendor: 'opencode-go', priority: 30, enabled: true },
      { id: 'oc-high', label: 'OC主号', vendor: 'opencode-go', priority: 90, enabled: true },
      { id: 'cc-main', label: 'CC主号', vendor: 'commandcode', priority: 70, enabled: true },
      { id: 'cc-muted', label: 'CC屏蔽', vendor: 'commandcode', priority: 95, enabled: true, excluded_models: ['glm-5'] },
    ],
    vendors: [{ id: 'opencode-go', name: 'OpenCode Go' }, { id: 'commandcode', name: 'CommandCode' }],
    selectedCredential: 'oc-high',
  });
  view.context.renderModelRows();
  const htmlOut = view.node('modelList').innerHTML;
  assert.ok(htmlOut.includes('多厂商共享 · 2'));
  assert.ok(htmlOut.includes('OC主号(90) → OC备号(30)'));
  assert.ok(htmlOut.includes('CC主号(70)'));
  assert.ok(!htmlOut.includes('CC屏蔽(95)'), 'excluded credential should not appear in active priority chain');
  assert.ok(htmlOut.includes('与当前映射厂商 CommandCode 不匹配'));
});
