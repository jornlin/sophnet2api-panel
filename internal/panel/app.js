'use strict';
/* SophNet2API 控制台前端：轻量、无依赖。 */
const LS_KEY = 'snet2a_key', LS_THEME = 'snet2a_theme';
const $ = id => document.getElementById(id);

function storedKey() { try { return localStorage.getItem(LS_KEY) || ''; } catch (e) { return ''; } }
function saveKey(v) { try { localStorage.setItem(LS_KEY, v); } catch (e) {} }
function clearKey() { try { localStorage.removeItem(LS_KEY); } catch (e) {} }

let theme = 'auto';
try { theme = localStorage.getItem(LS_THEME) || 'auto'; } catch (e) {}
function effTheme() {
  if (theme === 'light' || theme === 'dark') return theme;
  return window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
}
function applyTheme() { document.documentElement.setAttribute('data-theme', effTheme()); }

let view = 'overview';
let lastOverview = null;
let lastUsage = null;

/* ── HTTP ─────────────────────────────────────────────── */
async function api(path, opts) {
  opts = opts || {};
  const headers = Object.assign({ 'X-Requested-With': 'XMLHttpRequest' }, opts.headers || {});
  const key = storedKey();
  if (key) headers['Authorization'] = 'Bearer ' + key;
  if (opts.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json';
  const res = await fetch(path, { method: opts.method || 'GET', headers, body: opts.body });
  if (res.status === 401) {
    showGate('密钥无效，请重新输入');
    throw new Error('unauthorized');
  }
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch (e) { data = { raw: text }; }
  if (!res.ok) {
    const msg = (data && (data.error || data.message)) || ('HTTP ' + res.status);
    throw new Error(typeof msg === 'string' ? msg : JSON.stringify(msg));
  }
  return data;
}

let toastTimer = null;
function toast(msg, isErr) {
  const el = $('toast');
  el.textContent = msg;
  el.className = 'toast' + (isErr ? ' err' : '');
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 3200);
}

function esc(v) {
  return String(v == null ? '' : v).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
}
function fmtNum(v) {
  if (v == null || isNaN(v)) return '—';
  if (Math.abs(v) >= 1e6) return (v / 1e6).toFixed(2) + 'M';
  if (Math.abs(v) >= 1e4) return (v / 1e3).toFixed(1) + 'k';
  return String(v);
}
function fmtMoney(v) { return v == null ? '—' : '¥' + Number(v).toFixed(2); }
function fmtTime(s) { if (!s) return '—'; const d = new Date(s); return isNaN(d.getTime()) ? s : d.toLocaleString('zh-CN'); }

/* ── 视图切换 ─────────────────────────────────────────── */
const VIEWS = {
  overview: { title: '概览', load: loadOverview },
  accounts: { title: '账号', load: loadAccounts },
  keys:     { title: 'API Key', load: loadKeys },
  balance:  { title: '余额', load: loadBalance },
  models:   { title: '模型广场', load: loadModels },
  usage:    { title: '用量', load: loadUsage },
  requests: { title: '请求记录', load: loadRequests },
  services: { title: '服务', load: loadServices },
  billing:  { title: '账单', load: loadBilling },
  config:   { title: '设置', load: loadConfig },
  logs:     { title: '日志', load: loadLogs },
};

function switchView(v) {
  view = v;
  document.querySelectorAll('.nav a').forEach(a => a.classList.toggle('on', a.dataset.v === v));
  document.querySelectorAll('.view').forEach(s => { s.hidden = s.id !== 'v-' + v; });
  $('vtitle').textContent = (VIEWS[v] && VIEWS[v].title) || v;
  $('vmeta').textContent = '';
  if (VIEWS[v] && VIEWS[v].load) VIEWS[v].load().catch(e => toast(e.message || String(e), true));
}

/* ── 概览 ─────────────────────────────────────────────── */
async function loadOverview() {
  const d = await api('/panel/api/overview');
  lastOverview = d;
  if ($('ver')) $('ver').textContent = d.version || 'dev';
  const st = d.stats || {};
  $('ovStats').innerHTML = [
    stat('账号', st.accounts ?? 0, ''),
    stat('禁用', st.disabled ?? 0, (st.disabled ? 'bad' : '')),
    stat('冷却中', st.cooling ?? 0, (st.cooling ? 'warn' : '')),
    stat('在途', st.in_flight ?? 0, ''),
    stat('健康', d.health || '—', d.health === 'ok' ? 'ok' : (d.health === 'empty' ? 'warn' : '')),
  ].join('');
  $('sigDot').className = 'dot' + (d.health === 'ok' ? '' : ' bad');
  $('sigText').textContent = d.health === 'ok' ? '运行正常' : (d.health === 'empty' ? '无账号' : d.health);
  renderAccountTable('ovAccounts', d.accounts || [], false);
}

function stat(k, v, cls) {
  return `<div class="stat ${cls || ''}"><div class="v">${esc(v)}</div><div class="k">${esc(k)}</div></div>`;
}

function renderAccountTable(elId, rows, withActions) {
  const el = $(elId);
  if (!rows.length) { el.innerHTML = '<div class="body hint">暂无账号。到「账号」页登录或导入凭证。</div>'; return; }
  const head = `<thead><tr><th>UID</th><th>昵称/手机</th><th>状态</th><th>余额</th><th>组织</th>${withActions ? '<th>操作</th>' : ''}</tr></thead>`;
  const body = rows.map(r => {
    const disabled = r.disabled, cooling = r.cooling;
    const st = disabled ? '<span class="tag bad">禁用</span>' : cooling ? '<span class="tag warn">冷却</span>' : '<span class="tag ok">可用</span>';
    const bal = r.balance ? fmtMoney(r.balance.currentBalance) : '—';
    const acts = withActions ? `<td>
      <button class="btn sec" data-act="bal" data-uid="${esc(r.uid)}">余额</button>
      <button class="btn sec" data-act="${disabled ? 'enable' : 'disable'}" data-uid="${esc(r.uid)}">${disabled ? '启用' : '禁用'}</button>
      <button class="btn sec" data-act="refresh" data-uid="${esc(r.uid)}">续期</button>
      <button class="btn sec" data-act="deactivate" data-uid="${esc(r.uid)}">注销</button>
      <button class="btn sec" data-act="restore" data-uid="${esc(r.uid)}">恢复</button>
      <button class="btn danger" data-act="remove" data-uid="${esc(r.uid)}">删除</button></td>` : '';
    return `<tr><td class="mono">${esc(r.uid)}</td><td>${esc(r.nickname || '')}<div class="hint">${esc(r.phone || '')}</div></td><td>${st}</td><td class="mono">${esc(bal)}</td><td class="hint">${esc(r.org_id || '')}</td>${acts}</tr>`;
  }).join('');
  el.innerHTML = `<table>${head}<tbody>${body}</tbody></table>`;
}

/* ── 账号 ─────────────────────────────────────────────── */
async function loadAccounts() {
  const d = await api('/panel/api/overview');
  lastOverview = d;
  renderAccountTable('accTable', d.accounts || [], true);
}

async function actAccount(act, uid) {
  const base = '/panel/api/accounts/' + encodeURIComponent(uid);
  if (act === 'remove') { if (!confirm('确认删除账号 ' + uid + '？会同时删除账号文件')) return; }
  if (act === 'bal') { const r = await api(base + '/balance', { method: 'POST' }); toast('余额：' + fmtMoney(r.balance && r.balance.currentBalance)); await loadAccounts(); return; }
  if (act === 'refresh') { await api(base + '/refresh', { method: 'POST' }); toast('已续期'); return; }
  if (act === 'disable') { await api(base + '/disable', { method: 'POST' }); toast('已禁用'); await loadAccounts(); return; }
  if (act === 'enable') { await api(base + '/enable', { method: 'POST' }); toast('已启用'); await loadAccounts(); return; }
  if (act === 'remove') { await api(base + '/remove', { method: 'POST' }); toast('已删除'); await loadAccounts(); return; }
  if (act === 'deactivate') { if (!confirm('确认注销账号 ' + uid + '？30 天内重新登录可恢复')) return; await api(base + '/deactivate', { method: 'POST', body: JSON.stringify({ confirm: true }) }); toast('已注销'); await loadAccounts(); return; }
  if (act === 'restore') { await api(base + '/restore', { method: 'POST' }); toast('已恢复'); await loadAccounts(); return; }
}

async function smsLogin() {
  const phoneNumber = $('smsPhone').value.trim();
  const code = $('smsCode').value.trim();
  if (!phoneNumber || !code) { toast('请填手机号和验证码', true); return; }
  try {
    const r = await api('/panel/api/login/code', { method: 'POST', body: JSON.stringify({ phoneNumber, code, business: $('smsBiz').value.trim() || '0', client: '1' }) });
    toast('登录成功：' + (r.nickname || r.uid));
    $('smsCode').value = '';
    await loadAccounts();
  } catch (e) { toast(e.message, true); }
}

async function passwordLogin() {
  const account = $('pwdAccount').value.trim(), password = $('pwdPass').value;
  if (!account || !password) { toast('请填账号和密码', true); return; }
  try {
    const r = await api('/panel/api/login/password', { method: 'POST', body: JSON.stringify({ account, password, client: '1' }) });
    toast('登录成功：' + (r.nickname || r.uid));
    $('pwdPass').value = '';
    await loadAccounts();
  } catch (e) { toast(e.message, true); }
}

async function importAccount() {
  const raw = $('importJson').value.trim();
  if (!raw) { toast('请粘贴账号 JSON', true); return; }
  try {
    const r = await api('/panel/api/accounts/import', { method: 'POST', body: raw });
    toast('导入成功：' + (r.nickname || r.uid));
    $('importJson').value = '';
    await loadAccounts();
  } catch (e) { toast(e.message, true); }
}

/* ── Key / 余额 / 模型 / 用量 ─────────────────────────── */
async function loadKeys() {
  const d = await api('/panel/api/overview');
  const rows = d.accounts || [];
  const el = $('keysTable');
  if (!rows.length) { el.innerHTML = '<div class="body hint">暂无账号。</div>'; return; }
  el.innerHTML = `<table><thead><tr><th>UID</th><th>昵称</th><th>API Key</th><th>操作</th></tr></thead><tbody>` +
    rows.map(r => `<tr><td class="mono">${esc(r.uid)}</td><td>${esc(r.nickname || '')}</td><td class="mono">${r.has_api_key ? '已创建（scak-…）' : '—'}</td><td>
      <button class="btn sec" data-act="key" data-uid="${esc(r.uid)}">创建/复用 Key</button>
      <button class="btn sec" data-act="listkeys" data-uid="${esc(r.uid)}">Key 列表</button>
      <button class="btn sec" data-act="testkey" data-uid="${esc(r.uid)}">测试连通</button></td></tr>`).join('') + '</tbody></table>' +
    '<div id="keyListBox" class="body"></div>';
}

async function listKeysFor(uid) {
  try {
    const r = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/keys');
    const ks = r.keys || [];
    $('keyListBox').innerHTML = ks.length ? '<table><thead><tr><th>名称</th><th>Key</th><th>状态</th><th>创建时间</th><th>最后使用</th></tr></thead><tbody>' +
      ks.map(k => `<tr><td>${esc(k.name || '')}</td><td class="mono">${esc((k.apikey || '').slice(0, 14))}…</td><td>${esc(k.status || '')}</td><td class="mono">${esc(fmtTime(k.createdAt))}</td><td class="mono">${esc(fmtTime(k.lastUsedAt))}</td></tr>`).join('') + '</tbody></table>'
      : '<span class="hint">该账号项目下暂无 API Key。</span>';
  } catch (e) { toast(e.message, true); }
}

async function testKeyFor(uid) {
  try {
    const r = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/key/test', { method: 'POST' });
    toast(r.ok ? 'Key 有效（HTTP ' + r.status + '）' : 'Key 无效：' + (r.status || '') + ' ' + (r.message || ''), !r.ok);
  } catch (e) { toast(e.message, true); }
}

async function loadBilling() {
  const ov = await api('/panel/api/overview');
  const rows = ov.accounts || [];
  if (!rows.length) { $('billBox').innerHTML = '<div class="body hint">暂无账号。</div>'; return; }
  const uid = rows[0].uid;
  const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/billing');
  const b = d.billing || {};
  const dates = b.dates || [], cost = b.totalCost || [], tok = b.totalToken || [];
  const n = Math.min(dates.length, cost.length);
  let html = `<div class="stats">${stat('本月费用', fmtMoney(b.currentMonthFee), '')}${stat('预测月末', fmtMoney(b.estimateMonthFee), '')}${stat('区间', (d.begin || '') + ' ~ ' + (d.end || ''), '')}</div>`;
  html += '<table><thead><tr><th>日期</th><th>费用(CNY)</th><th>Tokens</th></tr></thead><tbody>';
  for (let i = 0; i < n; i++) {
    html += `<tr><td class="mono">${esc(dates[i])}</td><td class="mono">${fmtMoney(cost[i])}</td><td class="mono">${fmtNum(tok[i])}</td></tr>`;
  }
  html += '</tbody></table>';
  $('billBox').innerHTML = html;
}

async function loadServices() {
  const d = await api('/panel/api/services');
  const rows = d.accounts || [];
  $('svcTable').innerHTML = rows.length ? '<table><thead><tr><th>UID</th><th>组织</th><th>项目</th><th>服务数</th></tr></thead><tbody>' +
    rows.map(r => `<tr><td class="mono">${esc(r.uid)}</td><td class="mono">${esc(r.org_id || '')}</td><td class="mono">${esc(r.project_id || '')}</td><td class="mono">${r.count || 0}</td></tr>`).join('') + '</tbody></table>'
    : '<div class="body hint">暂无</div>';
}

async function createKeyFor(uid) {
  try {
    const r = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/key', { method: 'POST' });
    if (r && r.sudu_required) { toast('需要二次验证：先到官方控制台「验证身份」，或先完成 re-auth 再创建 Key', true); return; }
    if (r && r.api_key) {
      try { await navigator.clipboard.writeText(r.api_key); toast('Key 已创建并复制到剪贴板'); }
      catch (e) { toast('Key 已创建：' + r.api_key.slice(0, 12) + '…'); }
    } else { toast('已获取 Key'); }
    await loadKeys();
  } catch (e) { toast(e.message, true); }
}

async function loadBalance() {
  let dash = null;
  try { dash = await api('/panel/api/dashboard'); } catch (e) {}
  let dashBox = $('dashBox');
  if (dashBox) {
    const rows = (dash && dash.accounts) || [];
    const d0 = rows.length && rows[0].dashboard ? rows[0].dashboard : null;
    dashBox.innerHTML = d0 ? `<div class="stats">
      ${stat('本月费用', fmtMoney(d0.curMonthFee), '')}${stat('今日费用', fmtMoney(d0.todayFee), '')}
      ${stat('预测月末', fmtMoney(d0.estimateMonthFee), '')}${stat('本月 Tokens', fmtNum(d0.curMonthTokens), '')}
      ${stat('活跃 Key', d0.liveApiKeys ?? 0, '')}</div>` : '';
  }
  const d = await api('/panel/api/balance');
  const rows = d.accounts || [];
  $('balStats').innerHTML = '';
  if (!rows.length) { $('balTable').innerHTML = '<div class="body hint">暂无账号余额数据，到「账号」页点「刷新余额」。</div>'; return; }
  $('balTable').innerHTML = `<table><thead><tr><th>UID</th><th>总余额</th><th>充值余额</th><th>赠送余额</th><th>信控</th><th>欠费</th><th>阈值</th></tr></thead><tbody>` +
    rows.map(r => { const b = r.balance || {}; return `<tr><td class="mono">${esc(r.uid)}</td><td class="mono">${fmtMoney(b.currentBalance)}</td><td class="mono">${fmtMoney(b.currentBalanceWithoutGift)}</td><td class="mono">${fmtMoney(b.currentGiftBalance)}</td><td class="mono">${fmtMoney(b.creditLimit)}</td><td class="mono">${fmtMoney(b.currentDebt)}</td><td class="mono">${fmtMoney(b.balanceThreshold)}</td></tr>`; }).join('') + '</tbody></table>';
}

async function loadModels() {
  const d = await api('/panel/api/models');
  const rows = d.models || [];
  $('modelCount').textContent = rows.length + ' 个模型';
  if (!rows.length) { $('modTable').innerHTML = '<div class="body hint">暂无模型目录。网关拉取后可见。</div>'; return; }
  $('modTable').innerHTML = `<table><thead><tr><th>ID</th><th>名称</th><th>上下文</th><th>最大输出</th><th>价格(入/出)</th></tr></thead><tbody>` +
    rows.map(m => `<tr><td class="mono">${esc(m.id)}</td><td>${esc(m.name || '')}</td><td class="mono">${fmtNum(m.context_length)}</td><td class="mono">${fmtNum(m.max_output_tokens)}</td><td class="mono">${m.input_price != null ? (m.input_price + ' / ' + m.output_price) : '—'}</td></tr>`).join('') + '</tbody></table>';
}

async function loadRequests() {
  const d = await api('/panel/api/request_logs?limit=200');
  const es = d.entries || [];
  if (!es.length) { $('reqTable').innerHTML = '<div class="body hint">暂无请求记录。</div>'; return; }
  $('reqTable').innerHTML = `<table><thead><tr><th>时间</th><th>模型</th><th>账号</th><th>状态</th><th>ttfb</th><th>耗时</th><th>tok</th><th>结果</th></tr></thead><tbody>` +
    es.map(e => `<tr><td class="mono">${esc((e.time || '').slice(0, 19).replace('T', ' '))}</td><td class="mono">${esc(e.model || '')}</td><td class="hint">${esc(e.account || '')}</td><td class="mono">${e.status ?? '—'}</td><td class="mono">${e.ttfb_ms ?? '—'}</td><td class="mono">${e.duration_ms ?? '—'}</td><td class="mono">${e.prompt_tokens != null ? (e.prompt_tokens + '/' + (e.completion_tokens ?? 0)) : '—'}</td><td>${esc(e.outcome || '')}</td></tr>`).join('') + '</tbody></table>';
}

async function loadUsage() {
  const d = await api('/panel/api/usage?hours=72');
  lastUsage = d;
  const t = d.totals || {};
  $('usgStats').innerHTML = [stat('请求', t.requests ?? 0, ''), stat('错误', t.errors ?? 0, t.errors ? 'bad' : ''), stat('Prompt Tokens', fmtNum(t.prompt_tokens), ''), stat('Completion Tokens', fmtNum(t.completion_tokens), '')].join('');
  const by = d.by_model || [];
  $('usgTable').innerHTML = by.length ? `<table><thead><tr><th>模型</th><th>请求</th><th>错误</th><th>Prompt</th><th>Completion</th></tr></thead><tbody>` +
    by.map(x => `<tr><td class="mono">${esc(x.key || x.name || '')}</td><td class="mono">${x.requests ?? 0}</td><td class="mono">${x.errors ?? 0}</td><td class="mono">${fmtNum(x.prompt_tokens)}</td><td class="mono">${fmtNum(x.completion_tokens)}</td></tr>`).join('') + '</tbody></table>' : '<div class="body hint">暂无用量记录。</div>';
}

/* ── 设置 / 日志 ──────────────────────────────────────── */
async function loadConfig() {
  const raw = await api('/panel/api/config');
  $('cfgText').value = JSON.stringify(raw, null, 2);
  $('cfgMsg').textContent = '';
}

async function saveConfig() {
  let body;
  try { body = JSON.stringify(JSON.parse($('cfgText').value)); } catch (e) { toast('JSON 格式错误', true); return; }
  try {
    const r = await api('/panel/api/config', { method: 'POST', body });
    $('cfgMsg').textContent = r.restart_fields && r.restart_fields.length ? '需重启生效：' + r.restart_fields.join(', ') : '已保存并热生效';
    toast('已保存');
  } catch (e) { toast(e.message, true); }
}

async function loadLogs() {
  const d = await api('/panel/api/logs');
  const logs = d.logs || [];
  $('logBox').innerHTML = logs.length ? '<pre>' + esc(logs.map(l => `[${l.ch || 'sys'}] ${l.text}`).join('\n')) + '</pre>' : '<div class="hint">暂无日志</div>';
}

/* ── 门禁与初始化 ─────────────────────────────────────── */
function showGate(msg) {
  $('gate').hidden = false;
  $('gateMsg').textContent = msg || '';
}
function hideGate() { $('gate').hidden = true; }

function initEvents() {
  document.querySelectorAll('.nav a').forEach(a => a.addEventListener('click', () => switchView(a.dataset.v)));
  $('btnRefresh').addEventListener('click', () => switchView(view));
  $('btnLogout').addEventListener('click', () => { clearKey(); showGate(''); });
  $('gateGo').addEventListener('click', tryGate);
  $('gateKey').addEventListener('keydown', e => { if (e.key === 'Enter') tryGate(); });
  $('smsGo').addEventListener('click', smsLogin);
  $('pwdGo').addEventListener('click', passwordLogin);
  $('importGo').addEventListener('click', importAccount);
  $('accRefreshAll').addEventListener('click', async () => { try { await api('/panel/api/balance', { method: 'POST' }); toast('已刷新'); await loadAccounts(); } catch (e) { toast(e.message, true); } });
  $('cfgSave').addEventListener('click', saveConfig);
  $('logRefresh').addEventListener('click', () => loadLogs().catch(e => toast(e.message, true)));
  // 表格里的按钮事件委托
  document.addEventListener('click', e => {
    const btn = e.target.closest('button[data-act]');
    if (!btn) return;
    const act = btn.dataset.act, uid = btn.dataset.uid;
    if (act === 'key') createKeyFor(uid);
    else if (act === 'listkeys') listKeysFor(uid);
    else if (act === 'testkey') testKeyFor(uid);
    else actAccount(act, uid).catch(err => toast(err.message, true));
  });
}

async function tryGate() {
  saveKey($('gateKey').value.trim());
  try { await api('/panel/api/overview'); hideGate(); switchView('overview'); }
  catch (e) { showGate('密钥无效'); clearKey(); }
}

async function boot() {
  applyTheme();
  initEvents();
  // 探测是否已通过鉴权
  if (!storedKey()) {
    try { await api('/panel/api/overview'); } catch (e) { return; } // 服务端未设密钥，直接可用
  }
  try {
    await api('/panel/api/overview');
    hideGate();
    const d = await api('/panel/api/overview');
    if ($('ver')) $('ver').textContent = d.version || 'dev';
    switchView('overview');
  } catch (e) {
    showGate('');
  }
}

window.addEventListener('DOMContentLoaded', boot);
