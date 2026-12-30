'use strict';
/* SophNet2API 控制台前端：零依赖。所有交互走事件委托（CSP 禁内联脚本）。 */
const LS_KEY = 'snet2a_key', LS_THEME = 'snet2a_theme';
const $ = id => document.getElementById(id);

/* ── 基础工具 ─────────────────────────────────────────── */
function storedKey() { try { return localStorage.getItem(LS_KEY) || ''; } catch (e) { return ''; } }
function saveKey(v) { try { localStorage.setItem(LS_KEY, v); } catch (e) {} }
function clearKey() { try { localStorage.removeItem(LS_KEY); } catch (e) {} }

let theme = 'auto';
try { theme = localStorage.getItem(LS_THEME) || 'auto'; } catch (e) {}
function effTheme() {
  if (theme === 'light' || theme === 'dark') return theme;
  return window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
}
const S = () => ({
  user: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="8" r="4"/><path d="M4 21v-1a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v1"/></svg>',
  box: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 8l-9-5-9 5 9 5 9-5z"/><path d="M3 8v8l9 5 9-5V8"/><path d="M12 13v8"/></svg>',
  chart: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M3 3v18h18"/><path d="M7 15l4-5 3 3 4-6"/></svg>',
  pulse: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M3 12h4l2-7 4 14 2-7h6"/></svg>',
  list: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/></svg>',
  layers: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 2l10 5-10 5L2 7l10-5z"/><path d="M2 12l10 5 10-5"/><path d="M2 17l10 5 10-5"/></svg>',
  bill: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M6 2h12v20l-3-2-3 2-3-2-3 2V2z"/><path d="M9 7h6M9 11h6M9 15h4"/></svg>',
  terminal: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 17l6-5-6-5"/><path d="M12 19h8"/></svg>',
  key: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="7.5" cy="15.5" r="4.5"/><path d="M10.7 12.3L20 3M16 7l3 3M19 4l2 2"/></svg>',
  money: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9"/><path d="M8 9l4 4 4-4M12 13v5M9 14h6M9 17h6" stroke-linecap="round"/></svg>',
  clock: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2" stroke-linecap="round"/></svg>',
  info: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01" stroke-linecap="round"/></svg>',
  alert: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 3l10 18H2L12 3z"/><path d="M12 10v4M12 17h.01"/></svg>',
  check: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M20 6L9 17l-5-5"/></svg>',
  x: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 6L6 18M6 6l12 12"/></svg>',
  copy: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/></svg>',
  plus: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>',
  refresh: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg>',
  shield: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6l8-3z"/></svg>',
  gear: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>',
  sun: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
  moon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></svg>',
  gift: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="8" width="18" height="4" rx="1"/><path d="M5 12v8a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-8"/><path d="M12 8v13"/><path d="M12 8H7.5a2.5 2.5 0 1 1 0-5C11 3 12 8 12 8z"/><path d="M12 8h4.5a2.5 2.5 0 1 0 0-5C13 3 12 8 12 8z"/></svg>',
  empty: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M3 7l9-4 9 4v10l-9 4-9-4V7z"/><path d="M3 7l9 4 9-4M12 11v10"/></svg>',
  dash: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="7" height="9" rx="1.5"/><rect x="14" y="3" width="7" height="5" rx="1.5"/><rect x="14" y="12" width="7" height="9" rx="1.5"/><rect x="3" y="16" width="7" height="5" rx="1.5"/></svg>',
  cloud: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 10a5 5 0 0 0-9.7-1.5A4 4 0 0 0 6 16h11a3.5 3.5 0 0 0 1-6z"/></svg>',
  sliders: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/></svg>',
  eye: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-7 11-7 11 7 11 7-4 7-11 7-11-7-11-7z"/><circle cx="12" cy="12" r="3"/></svg>',
  search: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg>',
  trash: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><path d="M10 11v6M14 11v6"/></svg>',
});

function applyTheme() {
  const t = effTheme();
  document.documentElement.setAttribute('data-theme', t);
  if ($('btnTheme')) $('btnTheme').innerHTML = t === 'dark' ? S().sun : S().moon;
}
function cycleTheme() {
  theme = effTheme() === 'dark' ? 'light' : 'dark';
  try { localStorage.setItem(LS_THEME, theme); } catch (e) {}
  applyTheme();
}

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
function toast(msg, kind) {
  const el = $('toast');
  const isErr = kind === 'err' || kind === true;
  const isOk = !isErr && kind !== '' && kind !== false;
  const ic = isErr ? S().alert : (isOk ? S().check : S().info);
  el.innerHTML = ic + '<span>' + esc(msg) + '</span>';
  el.className = 'toast' + (isErr ? ' err' : (isOk ? ' ok' : ''));
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 3600);
}

/* ── 批量任务进度区（页面内、表格上方；轮询 /panel/api/batch/progress） ── */
let __batchTimer = null;
let __batchState = null;
let __batchResolve = null;

function batchHost() {
  const vr = $('viewRoot');
  if (!vr) return null;
  const boxes = vr.querySelectorAll('.box');
  for (const b of boxes) {
    if (b.querySelector('.toolbar') || b.querySelector('#accTable, #balTable, #invTable, .tbl-wrap')) return b;
  }
  return boxes[0] || null;
}
function batchRender() {
  const st = __batchState;
  if (!st) return;
  const host = batchHost();
  if (!host) return;
  let el = host.querySelector('.batch-panel');
  if (!el) {
    el = document.createElement('div');
    el.className = 'batch-panel';
    el.id = 'batchPanel';
    const anchor = host.querySelector('.toolbar');
    if (anchor && anchor.parentElement === host) anchor.insertAdjacentElement('afterend', el);
    else {
      const hdr = host.querySelector(':scope > header');
      if (hdr) hdr.insertAdjacentElement('afterend', el); else host.prepend(el);
    }
  }
  const pct = st.total > 0 ? Math.min(100, Math.round((st.done || 0) * 100 / st.total)) : (st.finished ? 100 : 0);
  el.className = 'batch-panel' + (st.error ? ' err' : (st.finished ? (st.failed ? ' err' : ' done') : ''));
  const parts = [];
  if (st.ok) parts.push('成功 ' + st.ok);
  if (st.failed) parts.push('失败 ' + st.failed);
  if (st.skipped) parts.push('跳过 ' + st.skipped);
  if (st.elapsed_ms) parts.push((st.elapsed_ms / 1000).toFixed(1) + 's');
  const results = st.results || [];
  const rows = results.slice(-200).reverse().map(x => {
    const tag = x.skipped ? '<span class="tag">跳过</span>' : (x.ok ? '<span class="tag ok">成功</span>' : '<span class="tag bad">失败</span>');
    const nm = x.nickname && x.nickname !== x.uid ? x.nickname + '（' + x.uid + '）' : (x.uid || '');
    return `<div class="bp-row">${tag}<span class="mono">${esc(nm)}</span><span class="bp-msg">${esc(x.message || '')}</span></div>`;
  }).join('');
  el.innerHTML = `
    <div class="bp-head">
      ${st.finished ? '' : '<span class="spin"></span>'}
      <span class="bp-label">${esc(st.label || '批量任务')}${st.finished ? ' · 完成' : ''}</span>
      <span class="mono">${st.done || 0} / ${st.total || 0}</span>
      <span class="grow"></span>
      <span class="hint">${esc(parts.join(' · '))}</span>
      <button class="btn ghost sm" data-act="batch-hide">收起</button>
    </div>
    <div class="bp-track"><div class="bp-fill" style="width:${pct}%"></div></div>
    ${rows ? `<div class="bp-results">${rows}</div>` : ''}`;
}
function batchHide() {
  __batchState = null;
  clearInterval(__batchTimer); __batchTimer = null;
  const el = $('batchPanel');
  if (el) el.remove();
  if (__batchResolve) { const r = __batchResolve; __batchResolve = null; r(null); }
}
function batchShow(label, total) {
  __batchState = { label: label || '批量任务', total: total || 0, done: 0, ok: 0, failed: 0, skipped: 0, elapsed_ms: 0, finished: false, results: [] };
  batchRender();
}
function batchUpdate(pv) {
  if (!__batchState) __batchState = { label: pv.label || '批量任务', total: pv.total || 0 };
  __batchState = Object.assign(__batchState, {
    label: __batchState.label || pv.label || '批量任务',
    total: pv.total || __batchState.total || 0,
    done: pv.done || 0, ok: pv.ok || 0, failed: pv.failed || 0, skipped: pv.skipped || 0,
    elapsed_ms: pv.elapsed_ms || 0, finished: !!pv.finished, results: pv.results || __batchState.results || [],
  });
  batchRender();
  if (pv.finished) { clearInterval(__batchTimer); __batchTimer = null; }
}
function batchError(msg) {
  __batchState = { label: msg || '批量任务失败', total: 0, done: 0, finished: true, error: true, results: [] };
  batchRender();
  clearInterval(__batchTimer); __batchTimer = null;
}
// runBatchTask：触发异步批量接口（POST）→ 轮询进度区直到完成，返回最终进度快照。
// 用户中途「收起」或切换视图（batchHide）时立即解套返回 null，不会留下悬挂 Promise / 误画到新视图。
async function runBatchTask(path, body, label, total) {
  batchShow(label, total || 0);
  const myState = __batchState;
  const alive = () => __batchState === myState;
  let start;
  try { start = await api(path, { method: 'POST', body: body || '{}' }); }
  catch (e) { if (alive()) batchError(e.message || '批量任务启动失败'); return null; }
  if (!alive()) return null;
  if (start && start.busy) { batchError(start.message || '同一类批量任务还在进行中'); toast(start.message || '批量任务还在进行中', 'warn'); return null; }
  if (!start || !start.task_id) { batchError('批量任务启动失败'); return null; }
  __batchState.total = start.total || total || 0;
  const id = start.task_id;
  return new Promise(resolve => {
    let done = false;
    const finish = v => {
      if (done) return; done = true;
      if (__batchResolve === finish) __batchResolve = null;
      clearInterval(__batchTimer); __batchTimer = null;
      resolve(v);
    };
    __batchResolve = finish;
    clearInterval(__batchTimer);
    const poll = async () => {
      if (done) return;
      try {
        const pv = await api('/panel/api/batch/progress?id=' + encodeURIComponent(id));
        if (done || !alive()) { finish(null); return; }
        if (!pv || pv.missing) { finish(null); return; }
        batchUpdate(pv);
        if (pv.finished) finish(pv);
      } catch (e) { finish(null); }
    };
    poll();
    __batchTimer = setInterval(poll, 700);
  });
}

// copyText 统一复制入口。
// 面板常通过 http://<局域网IP> 访问，那里不是安全上下文（非 localhost/HTTPS），
// navigator.clipboard 为 undefined——必须回退到 textarea + execCommand('copy')。
async function copyText(text) {
  text = text == null ? '' : String(text);
  // 1) Clipboard API（安全上下文）——可能被权限策略拒绝，失败继续回退。
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch (e) {}
  // 2) 传统 execCommand 回退：临时 textarea 选中复制。
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;';
    document.body.appendChild(ta);
    ta.focus({ preventScroll: true });
    ta.select();
    ta.setSelectionRange(0, text.length);
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch (e) {
    return false;
  }
}

function esc(v) {
  return String(v == null ? '' : v).replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
}
function fmtNum(v) {
  if (v == null || isNaN(v)) return '—';
  v = Number(v);
  if (Math.abs(v) >= 1e8) return (v / 1e8).toFixed(2) + '亿';
  if (Math.abs(v) >= 1e5) return (v / 1e4).toFixed(1) + '万';
  if (Math.abs(v) >= 1e4) return (v / 1e3).toFixed(1) + 'k';
  if (!Number.isInteger(v)) return v.toFixed(2);
  return v.toLocaleString('en-US');
}
function fmtMoney(v) { return v == null || isNaN(v) ? '—' : '¥' + Number(v).toFixed(2); }
// 信控额度是否可用于普通 API Key：仅 creditLimitScope=ALL 且未锁定才算。
// 实测（2026-12-20）：SOPHTEAM / SOPHTEAM_CODE 的信控（新用户额度）仅限 SophTeam Agent/Code，
// 普通 API Key 调用会 402「余额不足；另有 100 元新用户额度仅限 SophTeam Agent 使用」。
function creditUsableForAPI(b) {
  return !!(b && (+b.creditLimit || 0) > 0 && !b.creditLimitLocked && String(b.creditLimitScope || '').toUpperCase() === 'ALL');
}
// API 可用余额：上游 currentBalance = 充值 + 赠送 + 信控 − 欠费；
// 信控不可用于 API 时扣掉 creditLimit（只剩 充值 + 赠送 − 欠费）。
function usableBalance(b) {
  if (!b || b.currentBalance == null) return null;
  const cur = +b.currentBalance || 0;
  if ((+b.creditLimit || 0) <= 0 || creditUsableForAPI(b)) return cur;
  return cur - (+b.creditLimit || 0);
}
function creditScopeLabel(scope) {
  const s = String(scope || '').toUpperCase();
  return { ALL: '全部渠道', SOPHTEAM: 'SophTeam Agent', SOPHTEAM_CODE: 'SophTeam Code' }[s] || scope || '—';
}
// Team 专属可用额度（镜像后端 sophnet.Balance.SophteamQuota）：
// 普通 API 不可用的信控剩余（creditLimit − currentDebt，>0 部分，且未锁定）+ sophteamOnlyBalance。
// 这部分只能走 Sophteam Team 桥消耗，用于账号管理/余额看板的「Team 额度」列与选号判断。
function teamQuota(b) {
  if (!b) return 0;
  let q = 0;
  const c = +b.creditLimit || 0;
  if (c > 0 && !b.creditLimitLocked && !creditUsableForAPI(b)) {
    const rem = c - (+b.currentDebt || 0);
    if (rem > 0) q += rem;
  }
  const st = +b.sophteamOnlyBalance || 0;
  if (st > 0) q += st;
  return q;
}
// Team 额度构成文案（tooltip/副标题，纯文本）。
function teamQuotaBreakdown(b) {
  if (!b) return '';
  const parts = [];
  const c = +b.creditLimit || 0;
  if (c > 0 && !b.creditLimitLocked && !creditUsableForAPI(b)) {
    const rem = c - (+b.currentDebt || 0);
    if (rem > 0) parts.push(`信控剩余 ${fmtMoney(rem)}`);
  }
  const st = +b.sophteamOnlyBalance || 0;
  if (st > 0) parts.push(`SophTeam 专用 ${fmtMoney(st)}`);
  return parts.join(' + ');
}
// 余额下方小行灰字（信控/SophTeam 专用余额规则）：ALL 且未锁定的信控已计入余额，不再额外标注；
// API 不可用的信控标注实际可用范围（仅 SophTeam Agent/Code 可用）或已锁定；
// sophteamOnlyBalance（2026-12-29 上游新增）不计入 currentBalance，仅 SophTeam 渠道可用。
function creditNoteText(b) {
  if (!b) return '';
  const notes = [];
  const st = +b.sophteamOnlyBalance || 0;
  if (st > 0) notes.push(`另有 SophTeam 专用 ${fmtMoney(st)} 不计入`);
  const c = +b.creditLimit || 0;
  if (c > 0) {
    if (b.creditLimitLocked) notes.push('信控已锁定');
    else if (!creditUsableForAPI(b)) {
      const label = creditScopeLabel(b.creditLimitScope);
      notes.push(label && label !== '—' ? `仅 ${label} 可用` : `信控 ${fmtMoney(c)} 不可用于 API`);
    }
  }
  return notes.join(' · ');
}
// 可用余额构成文案（statCard 副标题，纯文本，会被 esc）。
function balanceBreakdownText(b) {
  if (!b) return '';
  let s = `充值 ${fmtMoney(b.currentBalanceWithoutGift)} + 赠送 ${fmtMoney(b.currentGiftBalance)}`;
  const credit = +b.creditLimit || 0;
  if (credit > 0 && creditUsableForAPI(b)) s += ` + 信控 ${fmtMoney(credit)}`;
  s += ` − 欠费 ${fmtMoney(b.currentDebt)}`;
  if (credit > 0 && !creditUsableForAPI(b)) {
    s += b.creditLimitLocked
      ? `（信控 ${fmtMoney(credit)} 已锁定，API 不可用）`
      : `（信控 ${fmtMoney(credit)} 仅 ${creditScopeLabel(b.creditLimitScope)} 可用，不计入 API 余额）`;
  }
  const st = +b.sophteamOnlyBalance || 0;
  if (st > 0) s += ` · 另有 SophTeam 专用 ${fmtMoney(st)}（不计入 API 余额）`;
  return s;
}
// 余额构成（HTML 版，用于账号详情）。
function balanceCompositionHTML(b) {
  if (!b) return '—';
  const parts = [`充值 ${fmtMoney(b.currentBalanceWithoutGift)}`, `赠送 ${fmtMoney(b.currentGiftBalance)}`];
  const credit = +b.creditLimit || 0;
  if (credit > 0) {
    if (creditUsableForAPI(b)) parts.push(`信控 ${fmtMoney(credit)}<span class="tag ok">API 可用</span>`);
    else if (b.creditLimitLocked) parts.push(`信控 ${fmtMoney(credit)}<span class="tag bad">已锁定</span>`);
    else parts.push(`信控 ${fmtMoney(credit)}<span class="tag warn">仅 ${esc(creditScopeLabel(b.creditLimitScope))} 可用</span>`);
  }
  parts.push(`欠费 ${fmtMoney(b.currentDebt)}`);
  const st = +b.sophteamOnlyBalance || 0;
  if (st > 0) parts.push(`SophTeam 专用 ${fmtMoney(st)}<span class="tag warn">仅 SophTeam 可用</span>`);
  return parts.join(' · ');
}
// 余额预警：API 可用余额低于生效阈值（未设置阈值 <=0 时按默认 1 元，与后端一致）。
function balanceThresholdOf(b) {
  const t = b ? (+b.balanceThreshold || 0) : 0;
  return t > 0 ? t : 1;
}
function isBalanceAlert(b) { return !!(b && usableBalance(b) < balanceThresholdOf(b)); }
function fmtTime(s) {
  if (!s) return '—';
  const d = new Date(s);
  // Go time.Time 零值序列化成 "0001-01-01T00:00:00Z"（omitempty 对结构体不生效），按没记录处理。
  if (isNaN(d.getTime()) || d.getFullYear() < 2000) return '—';
  const p = n => String(n).padStart(2, '0');
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
}
// 剩余时长：Xh Ym / Xm（已过期返回「已过期」）
function fmtDur(s) {
  if (!s) return '—';
  const t = new Date(s).getTime();
  if (isNaN(t)) return '—';
  let d = t - Date.now();
  if (d <= 0) return '已过期';
  const h = Math.floor(d / 3600000), m = Math.floor(d % 3600000 / 60000);
  if (d >= 86400000) return Math.floor(d / 86400000) + 'd ' + Math.floor(d % 86400000 / 3600000) + 'h';
  return h ? h + 'h ' + m + 'm' : m + 'm';
}
// 窄列用短格式：MM-DD HH:mm
function fmtTimeShort(s) {
  if (!s) return '—';
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const p = n => String(n).padStart(2, '0');
  return p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
}
function fmtTimeSec(s) {
  if (!s) return '—';
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const p = n => String(n).padStart(2, '0');
  return fmtTime(s) + ':' + p(d.getSeconds());
}
// fmtSec 毫秒 → 秒（保留 1 位小数）；null/NaN → '—'。
function fmtSec(ms) {
  if (ms == null || isNaN(ms)) return '—';
  return (Number(ms) / 1000).toFixed(1) + ' s';
}
function fmtUptime(sec) {
  if (sec == null) return '—';
  const d = Math.floor(sec / 86400), h = Math.floor(sec % 86400 / 3600), m = Math.floor(sec % 3600 / 60), s = Math.floor(sec % 60);
  return (d ? d + 'd ' : '') + (h ? h + 'h ' : '') + (m ? m + 'm ' : '') + (s + 's');
}
/* ── 紧凑数字（账号池用量列）─────────────────────────────
   799次 184.8M tok 3.38s 64.9/s 这种一行式：k / M / B 自动进位，不带千分位。 */
function fmtShortTok(v) {
  v = Number(v || 0);
  if (v >= 1e9) return (v / 1e9).toFixed(1).replace(/\.0$/, '') + 'B';
  if (v >= 1e6) return (v / 1e6).toFixed(1).replace(/\.0$/, '') + 'M';
  if (v >= 1e3) return (v / 1e3).toFixed(v >= 1e4 ? 0 : 1).replace(/\.0$/, '') + 'k';
  return String(Math.round(v));
}
function fmtMs(ms) {
  ms = Number(ms || 0);
  if (!ms) return '—';
  if (ms >= 1000) return (ms / 1000).toFixed(2) + 's';
  return Math.round(ms) + 'ms';
}
function fmtRate(v) { return v > 0 ? (v >= 100 ? Math.round(v) : v.toFixed(1)) + '/s' : '—'; }
/* 相对时间（「最近成功」列）：刚刚 / N 分钟前 / N 小时前 / N 天前。零值时间按没记录处理。 */
function fmtAgo(t) {
  if (!t) return '—';
  const d = new Date(t);
  if (isNaN(d.getTime()) || d.getFullYear() < 2000) return '—';
  const s = Math.floor((Date.now() - d.getTime()) / 1000);
  if (s < 60) return '刚刚';
  const m = Math.floor(s / 60);
  if (m < 60) return m + ' 分钟前';
  const h = Math.floor(m / 60);
  return h < 24 ? h + ' 小时前' : Math.floor(h / 24) + ' 天前';
}

function hl(text, kw) {
  const e = esc(text);
  if (!kw) return e;
  const k = esc(kw);
  try { return e.replace(new RegExp(k.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi'), m => '<mark>' + m + '</mark>'); } catch (err) { return e; }
}

/* ── 通用 UI 组件 ─────────────────────────────────────── */
function statCard(label, value, cls, sub, icon) {
  return `<div class="stat ${cls || ''}"><div class="k">${icon ? S()[icon] : ''}${esc(label)}</div><div class="v">${esc(value)}</div>${sub ? `<div class="d">${esc(sub)}</div>` : ''}</div>`;
}

const PAGE_SIZES = [10, 20, 50, 100];

/* clientTable：对本地数组做排序、分页并渲染。st = {page, size, sort, dir}。
   columns: [{key,label,sortable,right,render(row),sortVal(row)}] */
function clientTable(rows, columns, st, kw, opts) {
  opts = opts || {};
  const size = st.size || 20;
  let list = rows.slice();
  if (st.sort) {
    const col = columns.find(c => c.key === st.sort);
    if (col) {
      const sv = col.sortVal || (r => r[col.key]);
      const dir = st.dir === 'desc' ? -1 : 1;
      list.sort((a, b) => {
        let x = sv(a), y = sv(b);
        if (x == null) x = '';
        if (y == null) y = '';
        if (typeof x === 'number' && typeof y === 'number') return (x - y) * dir;
        return String(x).localeCompare(String(y), 'zh-CN', { numeric: true }) * dir;
      });
    }
  }
  const total = list.length;
  const pages = Math.max(1, Math.ceil(total / size));
  if (st.page > pages) st.page = pages;
  if (st.page < 1) st.page = 1;
  const paged = list.slice((st.page - 1) * size, st.page * size);
  const colCls = c => 'c-' + String(c.key || '').replace(/[^a-z0-9_-]/gi, '');
  let head = columns.map(c => {
    if (!c.sortable) return `<th class="${c.right ? 'right' : ''} ${colCls(c)}">${esc(c.label)}</th>`;
    const on = st.sort === c.key;
    return `<th class="sortable ${on ? 'on ' + (st.dir || 'asc') : ''} ${c.right ? 'right' : ''} ${colCls(c)}" data-tsort="${esc(c.key)}">${esc(c.label)}<span class="arr">▲</span></th>`;
  }).join('');
  // opts.colgroup: 为表格输出 <colgroup>（固定列宽，表格列宽受控、不随内容抖动）
  const group = opts.colgroup ? '<colgroup>' + columns.map(c => `<col class="${colCls(c)}">`).join('') + '</colgroup>' : '';
  let body = '';
  if (!paged.length) {
    body = `<tr><td colspan="${columns.length}"><div class="empty">${S().empty}<span>${esc(opts.empty || '暂无数据')}</span></div></td></tr>`;
  } else {
    body = paged.map(r => {
      const cls = opts.rowClick ? 'clickable' : '';
      const rid = opts.rowClick ? ` data-trow="${esc(opts.rowKey ? r[opts.rowKey] : '')}"` : '';
      return `<tr class="${cls}"${rid}>` + columns.map(c => `<td class="${c.mono ? 'mono' : ''} ${c.right ? 'right' : ''} ${colCls(c)}">${c.render ? c.render(r) : hl(r[c.key] == null ? '' : r[c.key], kw)}</td>`).join('') + '</tr>';
    }).join('');
  }
  let pager = '';
  if (total > 0) {
    const btns = [];
    const push = (p, label, disabled, on) => btns.push(`<button data-tpage="${p}" ${disabled ? 'disabled' : ''} class="${on ? 'on' : ''}">${label}</button>`);
    push(1, '«', st.page === 1, false);
    push(st.page - 1, '‹', st.page === 1, false);
    let from = Math.max(1, st.page - 2), to = Math.min(pages, st.page + 2);
    if (from > 1) btns.push('<span>…</span>');
    for (let p = from; p <= to; p++) push(p, p, false, p === st.page);
    if (to < pages) btns.push('<span>…</span>');
    push(st.page + 1, '›', st.page === pages, false);
    push(pages, '»', st.page === pages, false);
    pager = `<div class="pager"><span>共 <b class="mono">${total}</b> 条${st.sort ? ' · 排序 ' + esc(st.sort) + ' ' + (st.dir === 'desc' ? '↓' : '↑') : ''}</span><span class="grow"></span>
      <select data-tsize>${PAGE_SIZES.map(s => `<option value="${s}" ${s === size ? 'selected' : ''}>${s} 条/页</option>`).join('')}</select>${btns.join('')}</div>`;
  }
  return `<div class="tbl-wrap"><table>${group}<thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>${pager}`;
}

/* ── 弹层 ─────────────────────────────────────────────── */
function openDrawer(title, html, onMount) {
  const root = $('overlayRoot');
  root.innerHTML = `<div class="overlay" data-ovl><div class="drawer"><header><h3>${esc(title)}</h3><span style="flex:1"></span><button class="icon-btn" data-ovl-close aria-label="关闭">${S().x}</button></header><div class="dbody">${html}</div></div></div>`;
  if (onMount) onMount(root);
}
// openModalWide：宽版居中弹窗（账号详情等重内容），结构与 openAddAccount 一致。
function openModalWide(title, html, onMount, cls) {
  const root = $('overlayRoot');
  root.innerHTML = `<div class="modal-wrap" data-ovl>
    <div class="modal modal-wide ${cls || ''}">
      <div class="mhead"><h3>${esc(title)}</h3><span style="flex:1"></span><button class="icon-btn" data-ovl-close aria-label="关闭">${S().x}</button></div>
      <div class="mbody">${html}</div>
    </div></div>`;
  if (onMount) onMount(root);
}
function closeOverlay() {
  const root = $('overlayRoot');
  // 有挂起的确认/输入框时按「取消」结算，避免 Promise 永远挂起（Esc / 切视图也会走这里）
  const cm = root._cm, cp = root._cp;
  root._cm = null; root._cp = null; root._prev = '';
  root.innerHTML = '';
  if (cm) cm(false);
  if (cp) cp(null);
}

// 账号详情弹窗「改动后需刷新列表」标记：弹窗内任何写操作成功后置位，
// 关闭弹窗（x / 遮罩 / Esc）时若已置位则刷新当前视图，避免列表停留在旧快照上。
let overlayDirty = false;
function markOverlayDirty() { overlayDirty = true; }
function closeDrawer() {
  const dirty = overlayDirty;
  overlayDirty = false;
  drawerUid = null;
  closeOverlay();
  if (dirty) reloadCurrent();
}

function confirmModal(title, msg, okText, danger) {
  return new Promise(resolve => {
    const root = $('overlayRoot');
    const prev = root.innerHTML;
    root.innerHTML = `<div class="modal-wrap" data-cmodal><div class="modal"><h3>${esc(title)}</h3><p>${esc(msg)}</p><div class="acts"><button class="btn sec" data-cm="0">取消</button><button class="btn ${danger ? 'danger' : ''}" data-cm="1">${esc(okText || '确定')}</button></div></div></div>`;
    root._prev = prev;
    root._cm = resolve;
  });
}
function promptModal(title, msg, placeholder, value) {
  return new Promise(resolve => {
    const root = $('overlayRoot');
    const prev = root.innerHTML;
    root.innerHTML = `<div class="modal-wrap" data-cmodal><div class="modal"><h3>${esc(title)}</h3><p>${esc(msg)}</p><input id="cPrompt" type="text" placeholder="${esc(placeholder || '')}" value="${esc(value || '')}"><div class="acts"><button class="btn sec" data-cp="0">取消</button><button class="btn" data-cp="1">确定</button></div></div></div>`;
    root._cp = resolve;
    root._prev = prev;
    setTimeout(() => { const i = $('cPrompt'); if (i) { i.focus(); i.select(); } }, 30);
  });
}

/* ── 简易 SVG 图表 ────────────────────────────────────── */
function lineChart(series, opts) {
  // series: [{name, color, points:[{t, v}]}] 或单系列 [{t,v}]
  opts = opts || {};
  const W = 720, H = opts.height || 200, PL = 46, PR = 16, PT = 14, PB = 26;
  // 归一化：单系列直接是点数组；多系列是 [{points:[...]}]。
  const list = series.length && series[0].points ? series : [{ points: series, color: 'var(--accent)' }];
  const all = [];
  list.forEach(s => (s.points || []).forEach(p => all.push(p)));
  if (!all.length) return `<div class="empty">${S().empty}<span>${esc(opts.empty || '暂无数据')}</span></div>`;
  const xs = all.map(p => p.t);
  const ys = all.map(p => +p.v || 0);
  let maxY = Math.max.apply(null, ys), minY = Math.min(0, Math.min.apply(null, ys));
  if (maxY === minY) maxY = minY + 1;
  const normX = i => PL + (xs.length === 1 ? (W - PL - PR) / 2 : (W - PL - PR) * i / (xs.length - 1));
  const normY = v => PT + (H - PT - PB) * (1 - ((+v || 0) - minY) / (maxY - minY));
  let g = '';
  for (let k = 0; k <= 4; k++) {
    const y = PT + (H - PT - PB) * k / 4;
    const val = maxY - (maxY - minY) * k / 4;
    g += `<line class="grid-l" x1="${PL}" y1="${y}" x2="${W - PR}" y2="${y}" stroke-dasharray="3 4"/><text class="axis-t" x="${PL - 6}" y="${y + 3}" text-anchor="end">${esc(fmtNum(Math.round(val * 100) / 100))}</text>`;
  }
  const step = Math.max(1, Math.ceil(xs.length / 7));
  let ticks = '';
  for (let i = 0; i < xs.length; i += step) {
    ticks += `<text class="axis-t" x="${normX(i)}" y="${H - 8}" text-anchor="middle">${esc(String(xs[i]).slice(5))}</text>`;
  }
  const colors = ['var(--accent)', 'var(--ok)', 'var(--warn)'];
  let defs = '<defs><linearGradient id="gA" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--accent)" stop-opacity=".25"/><stop offset="1" stop-color="var(--accent)" stop-opacity="0"/></linearGradient></defs>';
  let paths = '';
  list.forEach((s, si) => {
    const pts = (s.points || s).map((p, i) => [normX(i), normY(p.v)]);
    if (!pts.length) return;
    const d = pts.map((p, i) => (i ? 'L' : 'M') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ');
    if (si === 0) {
      paths += `<path class="area-a" d="${d} L${pts[pts.length - 1][0].toFixed(1)} ${H - PB} L${pts[0][0].toFixed(1)} ${H - PB} Z"/>`;
      paths += `<path class="line-a" d="${d}" style="stroke:${s.color || colors[0]}"/>`;
    } else {
      paths += `<path class="line-b" d="${d}" style="stroke:${s.color || colors[si % colors.length]}"/>`;
    }
    pts.forEach((p, i) => {
      const v = (s.points || s)[i].v;
      paths += `<circle cx="${p[0].toFixed(1)}" cy="${p[1].toFixed(1)}" r="2.6" fill="${s.color || colors[si % colors.length]}"><title>${esc((s.points || s)[i].t)}: ${esc(fmtNum(v))}</title></circle>`;
    });
  });
  const legend = opts.legend ? `<div class="legend">${(opts.legend || []).map((l, i) => `<span><i style="background:${l.color || colors[i]}"></i>${esc(l.name)}</span>`).join('')}</div>` : '';
  return `<svg class="chart" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" style="height:${H}px">${defs}${g}${ticks}${paths}</svg>${legend}`;
}

function barChart(points, opts) {
  opts = opts || {};
  const W = 720, H = opts.height || 160, PL = 52, PR = 16, PT = 14, PB = 26;
  if (!points.length) return `<div class="empty">${S().empty}<span>${esc(opts.empty || '暂无数据')}</span></div>`;
  const maxY = Math.max.apply(null, points.map(p => +p.v || 0)) || 1;
  const bw = Math.min(26, (W - PL - PR) / points.length * 0.62);
  const stepX = (W - PL - PR) / points.length;
  let bars = '';
  points.forEach((p, i) => {
    const h = (H - PT - PB) * ((+p.v || 0) / maxY);
    const x = PL + stepX * i + (stepX - bw) / 2;
    const y = H - PB - h;
    bars += `<rect class="bar" x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${bw.toFixed(1)}" height="${Math.max(0, h).toFixed(1)}" rx="2"><title>${esc(p.t)}: ${esc(fmtNum(p.v))}</title></rect>`;
  });
  let ticks = '';
  const step = Math.max(1, Math.ceil(points.length / 7));
  for (let i = 0; i < points.length; i += step) {
    ticks += `<text class="axis-t" x="${(PL + stepX * i + stepX / 2).toFixed(1)}" y="${H - 8}" text-anchor="middle">${esc(String(points[i].t).slice(5))}</text>`;
  }
  let grid = '';
  for (let k = 0; k <= 2; k++) {
    const y = PT + (H - PT - PB) * k / 2;
    grid += `<line class="grid-l" x1="${PL}" y1="${y}" x2="${W - PR}" y2="${y}" stroke-dasharray="3 4"/><text class="axis-t" x="${PL - 6}" y="${y + 3}" text-anchor="end">${esc(maxY < 1 ? (Math.round(maxY * (1 - k / 2) * 1000) / 1000) : fmtNum(Math.round(maxY * (1 - k / 2))))}</text>`;
  }
  return `<svg class="chart" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" style="height:${H}px">${grid}${bars}${ticks}</svg>`;
}

/* ── 视图框架 ─────────────────────────────────────────── */
const NAV = [
  { grp: '运行', items: [
    { v: 'overview', t: '概览', icon: 'dash' },
    { v: 'accounts', t: '账号与Key', icon: 'user' },
    { v: 'models', t: '模型广场', icon: 'box' },
  ] },
  { grp: '用量与费用', items: [
    { v: 'usage', t: '用量统计', icon: 'chart' },
    { v: 'requests', t: '请求记录', icon: 'pulse' },
    { v: 'billing', t: '月度账单', icon: 'bill' },
  ] },
  { grp: '资源', items: [
    { v: 'balance', t: '余额看板', icon: 'money' },
    { v: 'invite', t: '邀请奖励', icon: 'gift' },
  ] },
  { grp: '系统', items: [
    { v: 'config', t: '系统设置', icon: 'sliders' },
    { v: 'logs', t: '运行日志', icon: 'terminal' },
  ] },
];
const VIEW_TITLES = {};
NAV.forEach(g => g.items.forEach(i => { VIEW_TITLES[i.v] = i.t; }));

const QS = {};   // 每视图的 UI 状态（筛选/分页/排序）
function qs(v, def) { if (!QS[v]) QS[v] = Object.assign({}, def); return QS[v]; }
let currentView = 'overview';

function renderNav() {
  $('navList').innerHTML = NAV.map(g => `<div class="grp">${esc(g.grp)}</div>` + g.items.map(i => `<a data-v="${i.v}" class="${i.v === currentView ? 'on' : ''}">${S()[i.icon]}<span>${esc(i.t)}</span></a>`).join('')).join('');
}
function switchView(v) {
  if (!VIEW_TITLES[v]) v = 'overview';
  currentView = v;
  batchHide();
  overlayDirty = false;
  closeOverlay(); drawerUid = null;
  renderNav();
  $('vtitle').textContent = VIEW_TITLES[v];
  $('vmeta').textContent = '';
  loadView(v).catch(e => { if (e.message !== 'unauthorized') toast(e.message || String(e), 'err'); });
}
async function loadView(v) {
  const root = $('viewRoot');
  // 清掉上一视图挂在 root 上的重绘回调（_accFilter/_balFilter/_billDraw/_logDraw/_usgDraw/_reqRefresh/_ovRedraw）
  // 防止切换后残留闭包被误调
  root._accFilter = root._balFilter = root._billDraw = root._logDraw = root._usgDraw = root._reqRefresh = null;
  root._ovRedraw = root._ovFilter = root._ovState = null;
  const fn = VIEWS[v];
  if (!fn) return;
  try {
    await fn(root);
  } catch (e) {
    if (e.message === 'unauthorized') return;
    root.innerHTML = `<div class="box"><div class="empty">${S().alert}<span>${esc(e.message || String(e))}</span></div></div>`;
  }
  // 视图重渲染后，若还有批量任务/结果，把进度区重新挂回表格上方
  if (__batchState) batchRender();
}

/* ── 视图：概览 ───────────────────────────────────────── */
/* 概览页余额预警：默认折叠成一行（账号多时上百条全铺开会挤掉整屏），展开后按可用余额升序
   （欠费最前）列出，点账号名直达详情。折叠状态在本次会话内跨重渲染保留。 */
let __ovBalAlertOpen = false;
function overviewBalAlertHTML(alerts) {
  if (!alerts.length) return '';
  const rows = alerts.slice().sort((x, y) => {
    const vx = usableBalance(x.balance), vy = usableBalance(y.balance);
    return (vx == null ? -Infinity : vx) - (vy == null ? -Infinity : vy);
  });
  const neg = rows.filter(a => (usableBalance(a.balance) ?? 0) < 0).length;
  const items = rows.map(a => {
    const nm = (a.nickname && a.nickname !== a.uid) ? a.nickname : a.uid;
    const v = usableBalance(a.balance);
    const thr = (+(a.balance && a.balance.balanceThreshold) || 0) > 0 ? +a.balance.balanceThreshold : DEFAULT_BAL_THRESHOLD;
    return `<button type="button" class="bal-alert-item${v != null && v < 0 ? ' neg' : ''}" data-act="acc-open" data-uid="${esc(a.uid)}" title="查看账号详情"><b>${esc(nm)}</b><span class="mono">${v == null ? '—' : fmtMoney(v)}</span><span class="hint">/ 阈值 ${fmtMoney(thr)}</span></button>`;
  }).join('');
  return `<details class="bal-alert" id="ovBalAlert"${__ovBalAlertOpen ? ' open' : ''}>
    <summary>${S().alert}<span>余额预警：<b>${alerts.length}</b> 个账号 API 可用余额低于阈值${neg ? `（其中欠费 ${neg} 个）` : ''}</span><span class="grow"></span><span class="bal-alert-caret"></span></summary>
    <div class="bal-alert-body">
      <div class="bal-alert-list">${items}</div>
      <div class="bal-alert-foot"><span class="hint">点账号名可打开详情；其余处理到「余额看板」充值或调整阈值。</span><span class="grow"></span><button class="btn sec sm" data-go="balance">打开余额看板</button></div>
    </div>
  </details>`;
}
/* ── 概览页账号状态表（分页/排序/筛选） ─────────────── */
const OV_STATE_OPTS = [['all', '全部账号'], ['alert', '余额预警'], ['cooling', '冷却中'], ['disabled', '已禁用'], ['enabled', '可用中'], ['missing', '缺 Key']];
function ovCols() {
  return [
    { key: 'account', label: '账号', sortable: true, sortVal: a => (a.nickname || '') + a.uid, render: a => {
      const nm = a.nickname && a.nickname !== a.uid ? a.nickname : '';
      return `<div class="acc-who"><b>${esc(nm || a.uid)}</b><div class="hint mono uid-line">${esc(a.uid)}${a.phone ? ' · ' + esc(a.phone) : ''}</div></div>`;
    } },
    { key: 'key', label: 'Key / 会话', sortable: true, sortVal: a => (a.key_state === 'ready' ? 0 : 2) + (a.token_state === 'expired' ? 0 : 1), render: a => `<div class="kvstack"><div class="kv-row">${a.key_state === 'ready' ? `<span class="tag ok"><span class="p"></span>已绑定</span><span class="mono hint">${esc(a.api_key_hint || '')}</span>` : '<span class="tag bad"><span class="p"></span>未绑定</span>'}</div><div>${tokenTag(a)}</div></div>` },
    { key: 'status', label: '状态', sortable: true, sortVal: a => a.disabled ? 3 : a.cooling ? 2 : a.balance_alert ? 1 : 0, render: a => `<div class="st-cell">${acctStatusTag(a)}${accBadges(a)}</div>` },
    { key: 'balance', label: '余额', sortable: true, right: true, mono: true, sortVal: a => { const v = a.balance ? usableBalance(a.balance) : null; return v == null ? -Infinity : v; }, render: a => balCell(a) },
    { key: 'team', label: 'Team 额度', sortable: true, right: true, mono: true, sortVal: a => a.balance ? teamQuota(a.balance) : -1, render: a => teamQuotaCell(a) },
    { key: 'usage', label: '累计用量', sortable: true, right: true, mono: true, sortVal: a => a.usage ? (a.usage.total_tokens || 0) : -1, render: a => accUsageCell(a) },
    { key: 'ok', label: '成功 / 失败', sortable: true, right: true, mono: true, sortVal: a => (a.success_count || 0) * 1000000 + (a.fail_total || 0), render: a => accOkCell(a) + (a.in_flight > 0 ? ` <span class="tag cyan" title="当前在途请求数">在途 ${a.in_flight}</span>` : '') },
    { key: 'last', label: '最近成功', sortable: true, right: true, mono: true, sortVal: a => accLastOk(a) || '', render: a => accRecentCell(a) },
    { key: 'ops', label: '', right: true, render: a => `<button class="btn sec sm" data-act="acc-open" data-uid="${esc(a.uid)}">详情</button>` },
  ];
}
function ovFilter(list, st) {
  const k = (st.q || '').trim().toLowerCase();
  return list.filter(a => {
    if (st.state === 'alert' && !a.balance_alert) return false;
    if (st.state === 'cooling' && !a.cooling) return false;
    if (st.state === 'disabled' && !a.disabled) return false;
    if (st.state === 'enabled' && (a.disabled || a.cooling)) return false;
    if (st.state === 'missing' && a.key_state === 'ready') return false;
    if (k && ![a.uid, a.nickname, a.phone, a.api_key_hint].join(' ').toLowerCase().includes(k)) return false;
    return true;
  });
}
function ovAccTable(list, st, kw) {
  if (!list.length) return `<div class="empty">${S().user}<span>还没有账号，到「账号与Key」页添加</span></div>`;
  const rows = ovFilter(list, st);
  return clientTable(rows, ovCols(), st, kw || '', { empty: '没有匹配的账号', rowClick: true, rowKey: 'uid', colgroup: true });
}
async function viewOverview(root) {
  // 先只拉内存态快照（overview + usage 都是进程内数据，约 10ms）；最近请求（读归档约 0.6s）异步后填。
  const [d, usage] = await Promise.all([
    api('/panel/api/overview'),
    api('/panel/api/usage?hours=24').catch(() => null),
  ]);
  lastOverview = d;
  $('ver').textContent = d.version || 'dev';
  $('vmeta').textContent = '运行 ' + fmtUptime(d.uptime_sec);
  const st = d.stats || {};
  const accs = d.accounts || [];
  const ready = st.keys_ready != null ? st.keys_ready : accs.filter(a => a.key_state === 'ready').length;
  const totalBal = accs.reduce((s, a) => s + (a.balance ? usableBalance(a.balance) || 0 : 0), 0);
  const restrictedCredit = accs.reduce((s, a) => s + (a.balance && !creditUsableForAPI(a.balance) ? (+a.balance.creditLimit || 0) : 0), 0);
  const sophteamOnly = accs.reduce((s, a) => s + (a.balance ? (+a.balance.sophteamOnlyBalance || 0) : 0), 0);
  const teamTotal = accs.reduce((s, a) => s + (a.balance ? teamQuota(a.balance) : 0), 0);
  const tot = (usage && usage.totals) || {};
  const successRate = (tot.requests || 0) > 0 ? Math.round(((tot.requests - (tot.errors || 0)) / tot.requests) * 100) + '%' : '—';
  $('sigDot').className = 'dot' + (d.health === 'ok' ? '' : (d.health === 'empty' ? ' warn' : ' bad'));
  $('sigText').textContent = d.health === 'ok' ? '运行正常' : (d.health === 'empty' ? '无账号' : d.health);

  const hours = (usage && usage.series || []).filter(p => p.scope === 'hour');
  const chartPts = hours.map(p => ({ t: p.t.slice(11), v: p.requests || 0 }));
  const sch = d.scheduler || {};
  const alerts = accs.filter(a => a.balance_alert);
  // 概览账号表的分页/排序/筛选状态（会话级保留，重进概览不丢）
  const ovState = qs('overview', { page: 1, size: 10, sort: 'usage', dir: 'desc', q: '', state: 'all' });
  const ovKw = (ovState.q || '').trim().toLowerCase();
  ovState.list = accs;

  root.innerHTML = `
    <div class="stats">
      ${statCard('账号总数', st.accounts ?? 0, '', (st.accounts || 0) - (ready || 0) > 0 ? ((st.accounts - ready) + ' 个缺 Key') : '全部有可用 Key', 'user')}
      ${statCard('可用 Key', ready ?? 0, ready > 0 ? 'ok' : 'warn', ready === 0 ? '网关无法推理' : '可直接调用', 'key')}
      ${statCard('总可用余额', fmtMoney(totalBal), 'accent', 'API 可用' + (restrictedCredit > 0 ? ` · 另有仅 SophTeam 可用的信控 ${fmtMoney(restrictedCredit)} 未计入` : '') + (sophteamOnly > 0 ? ` · SophTeam 专用余额 ${fmtMoney(sophteamOnly)} 未计入` : '') + (restrictedCredit <= 0 && sophteamOnly <= 0 ? ' · 各账号 API 可用余额之和' : ''), 'money')}
      ${statCard('Team 额度合计', fmtMoney(teamTotal), teamTotal > 0 ? 'accent' : '', teamTotal > 0 ? 'Team 桥可用（信控剩余 + SophTeam 专用）' : '无 Team 专属额度', 'layers')}
      ${statCard('禁用 / 冷却', (st.disabled ?? 0) + ' / ' + (st.cooling ?? 0), (st.disabled || st.cooling) ? 'warn' : '', '在途 ' + (st.in_flight ?? 0), 'shield')}
      ${statCard('近 24h 请求', fmtNum(tot.requests || 0), '', '错误 ' + (tot.errors || 0) + ' · 成功率 ' + successRate, 'pulse')}
      ${statCard('近 24h Tokens', fmtNum(tot.total_tokens || 0), '', '入 ' + fmtNum(tot.prompt_tokens || 0) + ' / 出 ' + fmtNum(tot.completion_tokens || 0), 'chart')}
    </div>
    ${ready === 0 && accs.length > 0 ? `<div class="notice warn" style="margin-bottom:16px">${S().alert}<div>当前没有账号绑定网关用 API Key，推理请求会返回 <code>503 no_api_key</code>。到「账号与Key」页点击某个账号，创建 Key 或粘贴已有的完整 Key（<code>scak-…</code>）。</div></div>` : ''}
    ${overviewBalAlertHTML(alerts)}
    ${sch.balance_interval_sec ? `<div class="row" style="margin-bottom:14px;gap:14px;font-size:12px;color:var(--ink-3)"><span>${S().clock} 调度器：</span>余额每 ${Math.round(sch.balance_interval_sec / 60)} 分钟刷新（上次 ${esc(fmtTime(sch.last_balance_at))}，下次 ${esc(fmtTime(sch.balance_next))}）</div>` : ''}
    <div class="grid-2">
      <div class="box">
        <header><h3>${S().chart}近 24 小时请求趋势</h3><span class="grow"></span><span class="hint">按小时</span></header>
        <div class="body">${barChart(chartPts, { height: 180, empty: '近 24 小时暂无请求' })}</div>
      </div>
      <div class="box">
        <header><h3>${S().clock}最近请求</h3><span class="grow"></span><button class="btn ghost sm" data-go="requests">查看全部</button></header>
        <div id="ovRecent"><div class="empty"><span class="spin"></span><span>正在加载最近请求…</span></div></div>
      </div>
    </div>
    <div class="box">
      <header><h3>${S().user}账号状态</h3><span class="grow"></span>
        <span class="hint" id="ovAccCount">共 ${ovState.list.length} 个</span>
        <button class="btn sec sm" data-act="ov-reload">${S().refresh}刷新</button>
        <button class="btn sec sm" data-go="accounts">管理账号</button></header>
      <div class="toolbar">
        <div class="search w-md">${S().search}<input type="text" data-ov-q placeholder="搜索 uid / 昵称 / 手机 / Key 尾号" value="${esc(ovState.q || '')}"></div>
        ${sel('data-ov-state', OV_STATE_OPTS, ovState.state)}
        <span class="grow"></span>
        <span class="hint">点击行打开账号详情</span>
      </div>
      <div id="ovAccTable" class="acc-tbl">${ovAccTable(ovState.list, ovState, ovKw)}</div>
    </div>`;
  const ovAlert = root.querySelector('#ovBalAlert');
  if (ovAlert) ovAlert.addEventListener('toggle', () => { __ovBalAlertOpen = ovAlert.open; });
  // 最近请求异步填充（不阻塞概览首屏）
  const ovReqGen = (root._ovReqGen = (root._ovReqGen || 0) + 1);
  api('/panel/api/request_logs?limit=8').then(reqs => {
    if (currentView !== 'overview' || root._ovReqGen !== ovReqGen) return;
    const box = $('ovRecent'); if (!box) return;
    const entries = (reqs && reqs.entries) || [];
    box.innerHTML = entries.length
      ? `<div class="tbl-wrap"><table><tbody>${entries.slice(0, 8).map(e => `<tr><td class="mono">${esc((e.time || '').slice(11, 19))}</td><td class="mono">${esc(e.model || '—')}</td><td><span class="tag ${e.ok ? 'ok' : 'bad'}">${e.status || e.outcome || '—'}</span></td><td class="mono right">${e.duration_ms != null ? fmtSec(e.duration_ms) : '—'}</td></tr>`).join('')}</tbody></table></div>`
      : `<div class="empty">${S().empty}<span>暂无请求记录</span></div>`;
  }).catch(() => {
    if (currentView === 'overview' && root._ovReqGen === ovReqGen) {
      const box = $('ovRecent'); if (box) box.innerHTML = `<div class="empty">${S().empty}<span>最近请求加载失败</span></div>`;
    }
  });
  // 排序 / 翻页 / 改每页条数：只重绘账号表，不重拉整页数据
  const redrawOvAcc = () => {
    const host = root.querySelector('#ovAccTable'); if (!host) return;
    const f = ovFilter(ovState.list, ovState);
    host.innerHTML = ovAccTable(ovState.list, ovState, (ovState.q || '').trim().toLowerCase());
    const c = root.querySelector('#ovAccCount');
    if (c) c.textContent = f.length === ovState.list.length ? ('共 ' + f.length + ' 个') : ('' + f.length + ' / ' + ovState.list.length + ' 个');
  };
  // 概览页账号表用自己的分页状态（不与账号页共用），翻页/排序回调挂在 root 上
  root._ovState = ovState;
  root._ovRedraw = redrawOvAcc;   // 供 rerenderTable / setPagerSize 统一调用（排序/翻页/改每页条数）
  // 阈值变化或首次渲染时同步计数（带上筛选后的数量）
  const c0 = root.querySelector('#ovAccCount');
  if (c0) { const f0 = ovFilter(ovState.list, ovState); c0.textContent = f0.length === ovState.list.length ? ('共 ' + f0.length + ' 个') : (f0.length + ' / ' + ovState.list.length + ' 个'); }
}

/* ── 视图：账号与 API Key（融合） ─────────────────────── */
let lastOverview = null;

function acctStatusTag(a) {
  const prio = a.priority ? '<span class="tag accent" title="优先消耗额度：新请求优先打到这些账号">优先</span> ' : '';
  if (a.disabled) {
    const why = (a.reason || '').trim();
    return prio + `<span class="tag bad" title="${esc(why || '已禁用')}"><span class="p"></span>禁用</span>`;
  }
  if (a.cooling) {
    const lv = a.cooldown_level ? `（第 ${a.cooldown_level} 档）` : '';
    const tip = (a.reason || '冷却中') + lv + (a.until ? ' · 至 ' + fmtTime(a.until) : '');
    return prio + `<span class="tag warn" title="${esc(tip)}"><span class="p"></span>冷却${a.cooldown_level ? ' ' + a.cooldown_level : ''}</span>`;
  }
  return prio + '<span class="tag ok"><span class="p"></span>可用</span>';
}
function tokenTag(a) {
  const t = a.token_state;
  if (t === 'ok') return '<span class="tag ok">有效</span>';
  if (t === 'expiring') return '<span class="tag warn" title="5 分钟内到期">将到期</span>';
  if (t === 'expired') return '<span class="tag bad">已过期</span>';
  return '<span class="tag">未知</span>';
}
function keyTag(a) {
  if (a.key_state === 'ready') return `<span class="tag ok"><span class="p"></span>已绑定</span> <span class="mono hint">${esc(a.api_key_hint || '')}</span>`;
  return '<span class="tag bad"><span class="p"></span>未绑定</span>';
}

const ACC_STATE_OPTS = [['all', '全部状态'], ['ready', 'Key 已绑定'], ['missing', '缺 Key'], ['enabled', '可用中'], ['cooling', '冷却中'], ['disabled', '已禁用'], ['alert', '余额预警']];
const ACC_TOKEN_OPTS = [['all', '全部会话'], ['ok', '有效'], ['expiring', '即将到期 (<5m)'], ['expired', '已过期']];
const ACC_BAL_OPTS = [['all', '全部余额'], ['zero', '无余额/未刷新'], ['low', '< ¥10'], ['mid', '¥10–100'], ['high', '≥ ¥100']];
const BAL_FILTER_OPTS = [['all', '全部余额'], ['ok', '有余额'], ['zero', '余额 ≤ 0'], ['alert', '余额预警'], ['team', '有 Team 额度'], ['debt', '有欠费'], ['nobal', '未刷新余额']];
const BAL_SCOPE_OPTS = [['all', '全部信控范围'], ['all_scope', 'API 可用（ALL）'], ['team_scope', '仅 Team 可用'], ['none', '无信控']];
const ACC_USAGE_OPTS = [['all', '全部用量'], ['used', '有调用'], ['unused', '未调用']];
const ACC_ACTIVITY_OPTS = [['all', '全部运行态'], ['inflight', '有在途'], ['failing', '有失败']];
const ACC_PWD_OPTS = [['all', '全部密码'], ['set', '已保存密码'], ['unset', '未保存密码'], ['changed', '改过密码']];
// 工具栏统一下拉（options: [[value,label],...]），尺寸默认 w-sm（120px）。
function sel(attr, opts, cur, cls) {
  return `<select class="${cls || 'w-sm'}" ${attr}>${opts.map(o => `<option value="${esc(o[0])}" ${cur === o[0] ? 'selected' : ''}>${esc(o[1])}</option>`).join('')}</select>`;
}

// 账号筛选单一事实来源（切换状态/会话/余额/用量/关键词共用）。
function accFilter(list, st) {
  const k = (st.q || '').trim().toLowerCase();
  return list.filter(a => {
    if (st.state === 'ready' && a.key_state !== 'ready') return false;
    if (st.state === 'missing' && a.key_state === 'ready') return false;
    if (st.state === 'disabled' && !a.disabled) return false;
    if (st.state === 'cooling' && !a.cooling) return false;
    if (st.state === 'enabled' && (a.disabled || a.cooling)) return false;
    if (st.state === 'alert' && !a.balance_alert) return false;
    if (st.token && st.token !== 'all' && (a.token_state || 'unknown') !== st.token) return false;
    if (st.bal && st.bal !== 'all') {
      const v = a.balance ? usableBalance(a.balance) : null;
      if (st.bal === 'zero' && v !== null) return false;
      if (st.bal === 'low' && !(v != null && v < 10)) return false;
      if (st.bal === 'mid' && !(v != null && v >= 10 && v < 100)) return false;
      if (st.bal === 'high' && !(v != null && v >= 100)) return false;
    }
    if (st.used && st.used !== 'all') {
      const n = a.usage ? (a.usage.requests || a.usage.total_tokens || 0) : 0;
      if (st.used === 'used' && !(n > 0)) return false;
      if (st.used === 'unused' && n > 0) return false;
    }
    if (st.act && st.act !== 'all') {
      if (st.act === 'inflight' && !(a.in_flight > 0)) return false;
      if (st.act === 'failing' && !(a.fail_total > 0)) return false;
    }
    if (st.pwd && st.pwd !== 'all') {
      if (st.pwd === 'set' && !a.has_password) return false;
      if (st.pwd === 'unset' && a.has_password) return false;
      if (st.pwd === 'changed' && !a.password_set_at) return false;
    }
    if (k) {
      const pwLabel = a.password_set_at ? '密码已设置' : (a.has_password ? '密码已保存' : '密码未设置');
      const hay = [a.uid, a.nickname, a.phone, a.org_id, a.project_id, a.api_key_hint, a.realm, pwLabel].join(' ').toLowerCase();
      if (!hay.includes(k)) return false;
    }
    return true;
  });
}

/* 余额分级：负值(欠费)红 / 低于预警阈值黄 / 正常灰。返回 {cls, txt}；
   余额未刷新（无 balance）返回 null，由单元格显示 —。
   阈值来自 balance.balanceThreshold（面板可改，默认 1）；0/缺失按 1 算。 */
const DEFAULT_BAL_THRESHOLD = 1;
function balanceTier(b) {
  const v = usableBalance(b);
  if (v == null) return null;
  const thr = balanceThresholdOf(b);
  if (v < 0) return { cls: 'bal-bad', txt: fmtMoney(v), v };
  if (v < thr) return { cls: 'bal-warn', txt: fmtMoney(v), v };
  return { cls: 'bal-ok', txt: fmtMoney(v), v };
}

/* 余额单元格：数字按等级着色（红=欠费/负值、黄=低于预警阈值、正常色），
   低于阈值即黄色（预警状态也在 title 里注明）；下方小行灰字标注不可用信控的可用范围
   （仅 SophTeam Agent/Code 可用 / 已锁定）；悬停给完整构成。无余额数据返回 —。 */
function balCellHTML(b, alert) {
  const t = balanceTier(b);
  if (!t) return '<span class="dim">—</span>';
  let tip = balanceBreakdownText(b);
  if (alert) tip += ' · 低于预警阈值 ' + fmtMoney(b.balanceThreshold);
  const note = creditNoteText(b);
  return `<div class="bal-cell"><span class="bal-num ${t.cls}" title="${esc(tip)}">${esc(t.txt)}</span>` +
    (note ? `<span class="bal-note" title="${esc(tip)}">${esc(note)}</span>` : '') + '</div>';
}
function balCell(a) { return balCellHTML(a.balance, a.balance_alert); }

/* 金额单元格（余额看板通用）：负数标红并说明成因（上游把充值/赠送扣成负值 = 花超了），
   0 弱化为灰；悬停给原始口径。 */
function moneyCell(v, title) {
  if (v == null || isNaN(v)) return '<span class="dim">—</span>';
  const n = Number(v);
  const txt = fmtMoney(n);
  if (n < 0) return `<span class="bal-num bal-bad" title="${esc(title || '上游返回为负值（已超出充值/赠送额度）')}">${esc(txt)}</span>`;
  if (n === 0) return `<span class="dim" title="${esc(title || '0')}">${esc(txt)}</span>`;
  return `<span title="${esc(title || txt)}">${esc(txt)}</span>`;
}

/* Team 额度单元格：Team 桥可消耗的额度（信控剩余 + SophTeam 专用余额）。
   有额度显示金额 + 构成说明，为 0/未知显示「—」，title 带构成与口径。 */
function teamQuotaCell(a) {
  const b = a.balance;
  if (!b) return '<span class="dim">—</span>';
  const q = teamQuota(b);
  if (q <= 0) return '<span class="dim" title="无 Team 专属额度（无不可 API 信控 + 无 SophTeam 专用余额）">—</span>';
  const txt = fmtMoney(q);
  const tip = 'Team 额度 ' + txt + '（' + teamQuotaBreakdown(b) + '）· 仅 Team 桥可用，普通 API 不可用';
  return `<div class="bal-cell"><span class="bal-num bal-accent" title="${esc(tip)}">${esc(txt)}</span>` +
    `<span class="bal-note" title="${esc(tip)}">Team 额度</span></div>`;
}

/* isNewAccount：入库时间在 7 天内 → 视为新入库账号（列表里标「新」）。 */
function isNewAccount(a) { return !!(a.created_at && Date.now() - new Date(a.created_at).getTime() < 7 * 86400000); }

/* 账号池「用量」单元格：799 次 184.8M tok 3.38s 64.9/s，一行紧凑排布。
   口径 = 该账号全历史累计（usage 是 usage.Recorder 的 Life 口径，窗口不滑动）。
   3.38s / 64.9/s 取最近一次成功样本（没有样本退回均值）；无调用记录显示 —，不显示假零。 */
function accUsageCell(a) {
  const u = a.usage;
  if (!u || !u.requests) return '<span class="us-none" title="没有调用记录">—</span>';
  const cnt = fmtNum(u.requests);
  const tok = u.total_tokens ? fmtShortTok(u.total_tokens) : '—';
  const lat = a.usage_last_latency_ms || u.avg_latency_ms || 0;
  const tps = a.usage_last_tokens_per_second || u.avg_tokens_per_second || 0;
  const title = '全历史：' + cnt + ' 次调用（失败 ' + fmtNum(u.errors || 0) + '）' +
    ' · ' + (u.total_tokens || 0).toLocaleString('en-US') + ' tok' +
    ' · 入 ' + (u.prompt_tokens || 0).toLocaleString('en-US') + ' / 出 ' + (u.completion_tokens || 0).toLocaleString('en-US') +
    ' · 最近一次成功 ' + (a.usage_last_latency_ms ? fmtMs(a.usage_last_latency_ms) : '—') +
    (a.usage_last_tokens_per_second ? ' @ ' + fmtRate(a.usage_last_tokens_per_second) : '') +
    ' · 平均 ' + fmtMs(u.avg_latency_ms) + ' @ ' + fmtRate(u.avg_tokens_per_second);
  return `<span class="us-line" title="${esc(title)}">` +
    `<b class="c-cnt">${esc(cnt)}</b><em>次</em>` +
    `<b class="c-tok">${esc(tok)}</b><em>tok</em>` +
    `<b class="c-lat">${esc(fmtMs(lat))}</b>` +
    `<b class="c-rate">${esc(fmtRate(tps))}</b></span>`;
}
/* 账号池「成功 / 失败」列：累计成功 / 累计失败（pool 的只增计数器）。失败为 0 时弱化显示。 */
function accOkCell(a) {
  const ok = a.success_count || 0;
  const fail = a.fail_total || 0;
  const total = ok + fail;
  const rate = total ? ok / total : 0;
  const title = '累计成功 ' + ok.toLocaleString('en-US') + ' / 失败 ' + fail.toLocaleString('en-US') +
    (total ? ' · 成功率 ' + (rate * 100).toFixed(1) + '%' : '') +
    (a.err_count ? ' · 连续失败 ' + a.err_count : '');
  const failHtml = fail ? `<span class="fail">${fmtNum(fail)}</span>` : '<span class="dim">0</span>';
  return `<span class="okfail" title="${esc(title)}"><b class="ok">${fmtNum(ok)}</b><i>x</i>${failHtml}</span>`;
}

/* 账号池「最近成功」列：pool 的 last_success_at 与台账的 usage_last_ok 取较晚者（两者记录点不同）。
   Go 的 time.Time 零值不会被 omitempty 省略，序列化成 "0001-01-01T00:00:00Z"——必须按
   "没记录" 处理，否则 new Date() 得到负时间戳会走错分支。 */
function validTime(s) {
  if (!s) return 0;
  const t = new Date(s).getTime();
  return (!isNaN(t) && t > 0) ? t : 0;
}
function accLastOk(a) {
  const t1 = validTime(a.last_success_at);
  const t2 = validTime(a.usage_last_ok);
  if (t2 > t1) return a.usage_last_ok;
  return t1 ? a.last_success_at : '';
}
function accRecentCell(a) {
  const t = accLastOk(a);
  if (!t) return '<span class="dim">—</span>';
  const title = fmtTimeSec(t);
  return `<span class="mono hint ago" title="${esc(title)}">${esc(fmtAgo(t))}</span>`;
}
/* 状态列副徽章（主行状态标签放不下的补充信息）：禁用原因 / 冷却倒计时 / 连续错误。
   主行只放 优先/可用/冷却/禁用 标签，保证「优先 冷却」等并排一行不换行；
   错误/原因类信息放在下方一行小号灰字展示。 */
function accBadges(a) {
  const out = [];
  if (a.disabled) {
    const why = (a.reason || '').trim();
    if (why) out.push(`<span class="st-reason" title="${esc(why)}">${esc(why)}</span>`);
  }
  const le = (a.last_error || '').trim();
  if (le && !(a.disabled && le === (a.reason || '').trim())) {
    out.push(`<span class="st-reason" title="最近错误：${esc(le)}">${esc(le)}</span>`);
  }
  if (a.cooling && a.until) {
    const left = fmtDur(a.until);
    const lv = a.cooldown_level ? ` · 第 ${a.cooldown_level} 档` : '';
    if (left !== '已过期') out.push(`<span class="badge-mute" title="${esc(a.reason || '冷却中')}${lv} · 至 ${esc(fmtTime(a.until))}">冷却 ${esc(left)}</span>`);
  }
  if (a.err_count > 0) out.push(`<span class="badge-mute" title="连续错误计数，成功一次清零">连续错 ${a.err_count}</span>`);
  return out.length ? `<div class="subbadges">${out.join('')}</div>` : '';
}

async function viewAccounts(root) {
  const d = await api('/panel/api/overview');
  lastOverview = d;
  const st = qs('accounts', { page: 1, size: 20, sort: 'usage', dir: 'desc', q: '', state: 'all', token: 'all', bal: 'all', used: 'all', act: 'all', pwd: 'all' });
  const all = (d.accounts || []).slice();
  // stats
  const ready = all.filter(a => a.key_state === 'ready').length;
  const tokExpired = all.filter(a => a.token_state === 'expired').length;
  const tokExpiring = all.filter(a => a.token_state === 'expiring').length;
  const alertCnt = all.filter(a => a.balance_alert).length;
  const pwdSet = all.filter(a => a.has_password).length;
  const inflight = all.reduce((s, a) => s + (a.in_flight || 0), 0);
  const teamTotal = all.reduce((s, a) => s + (a.balance ? teamQuota(a.balance) : 0), 0);
  const sumOk = all.reduce((s, a) => s + (a.success_count || 0), 0);
  const sumFail = all.reduce((s, a) => s + (a.fail_total || 0), 0);
  const sumTok = all.reduce((s, a) => s + ((a.usage && a.usage.total_tokens) || 0), 0);
  const successRate = (sumOk + sumFail) ? (sumOk / (sumOk + sumFail) * 100).toFixed(1) + '%' : '—';
  const kw = (st.q || '').trim().toLowerCase();
  const rows = accFilter(all, st);
  const cols = [
    { key: 'account', label: '账号', sortable: true, sortVal: a => (a.nickname || '') + a.uid, render: a => {
      const nm = a.nickname && a.nickname !== a.uid ? a.nickname : '';
      const extraRaw = [a.uid ? 'UID ' + a.uid : '', a.phone || ''].filter(Boolean).join(' · ');
      const extra = [a.uid ? 'UID ' + hl(a.uid, kw) : '', a.phone ? hl(a.phone, kw) : ''].filter(Boolean).join(' · ');
      return `<div class="acc-who"><b>${hl(nm || a.uid, kw)}</b>${a.realm && a.realm !== 'cn' ? ' <span class="tag mute">国际</span>' : ''}
        <div class="hint mono uid-line" title="${esc(extraRaw)}">${extra}</div></div>`;
    } },
    { key: 'created_at', label: '入库时间', sortable: true, sortVal: a => a.created_at || '', render: a => a.created_at ? `<span class="mono hint ${isNewAccount(a) ? 'new-tag' : ''}" title="${esc(fmtTime(a.created_at))}"><span class="cr-full">${esc(fmtTimeShort(a.created_at))}</span><span class="cr-short">${esc(fmtDate(a.created_at).slice(5))}</span></span>` : '—' },
    { key: 'status', label: '状态', sortable: true, sortVal: a => a.disabled ? 3 : a.cooling ? 2 : a.balance_alert ? 1 : 0, render: a => `<div class="st-cell">${acctStatusTag(a)}${accBadges(a)}</div>` },
    { key: 'key', label: 'Key / 会话', sortable: true, sortVal: a => (a.key_state === 'ready' ? 0 : 2) + (a.token_state === 'expired' ? 0 : 1), render: a => {
      const kt = a.key_state === 'ready'
        ? `<span class="tag ok"><span class="p"></span>已绑定</span><span class="mono hint">${esc(a.api_key_hint || '')}</span>`
        : '<span class="tag bad"><span class="p"></span>未绑定</span>';
      return `<div class="kvstack"><div class="kv-row">${kt}</div><div>${tokenTag(a)}</div></div>`;
    } },
    { key: 'balance', label: '余额', sortable: true, right: true, mono: true, sortVal: a => { const v = a.balance ? usableBalance(a.balance) : null; return v == null ? -Infinity : v; } /* 未刷新余额排最前（升序最危险） */, render: a => balCell(a) },
    { key: 'team', label: 'Team 额度', sortable: true, right: true, mono: true, sortVal: a => a.balance ? teamQuota(a.balance) : -1, render: a => teamQuotaCell(a) },
    { key: 'usage', label: '累计用量', sortable: true, right: true, mono: true, sortVal: a => a.usage ? (a.usage.total_tokens || 0) : -1, render: a => accUsageCell(a) },
    { key: 'ok', label: '成功 / 失败', sortable: true, right: true, mono: true, sortVal: a => (a.success_count || 0) * 1000000 + (a.fail_total || 0), render: a => accOkCell(a) + (a.in_flight > 0 ? ` <span class="tag cyan" title="当前在途请求数">在途 ${a.in_flight}</span>` : '') },
    { key: 'last', label: '最近成功', sortable: true, right: true, mono: true, sortVal: a => accLastOk(a) || '', render: a => accRecentCell(a) },
    { key: 'password', label: '密码', sortable: true, sortVal: a => a.has_password ? 1 : 0, render: a => a.has_password
      ? `<span class="pwd-state"><span class="tag ok"><span class="p"></span>已设置</span><button class="pwd-ic" data-act="pwd-eye" data-uid="${esc(a.uid)}" title="查看密码" aria-label="查看密码">${S().eye}</button></span>`
      : `<span class="pwd-state"><span class="tag tag-plain"><span class="p"></span>未设置</span><button class="pwd-ic" data-act="pwd-set-random" data-uid="${esc(a.uid)}" title="设置随机密码" aria-label="设置随机密码">${S().gear}</button></span>` },
    { key: 'ops', label: '操作', right: true, render: a => `<div class="ops">
      <button class="btn ghost sm opt" data-act="acc-refresh" data-uid="${esc(a.uid)}" title="续期会话">续期</button>
      <button class="btn ghost sm opt" data-act="acc-bal" data-uid="${esc(a.uid)}" title="刷新余额">余额</button>
      ${a.disabled ? '' : `<button class="btn ghost sm" data-act="acc-priority" data-on="${a.priority ? '0' : '1'}" data-uid="${esc(a.uid)}" title="优先消耗该账号额度，直至消耗完">${a.priority ? '取消优' : '优先'}</button>`}
      <button class="btn ghost sm" data-act="${a.disabled ? 'acc-enable' : 'acc-disable'}" data-uid="${esc(a.uid)}" title="${a.disabled ? '启用该账号' : '禁用该账号，网关不再调度它'}">${a.disabled ? '启用' : '禁用'}</button>
      <button class="btn sec sm" data-act="acc-open" data-uid="${esc(a.uid)}">管理</button>
    </div>` },
  ];
  root.innerHTML = `
    <div class="stats">
      ${statCard('账号', all.length, '', (inflight ? '在途 ' + inflight + ' 个请求' : '当前无在途请求'), 'user')}
      ${statCard('累计调用', fmtNum(sumOk + sumFail), '', '成功 ' + fmtNum(sumOk) + ' / 失败 ' + fmtNum(sumFail) + ' · 成功率 ' + successRate, 'pulse')}
      ${statCard('累计 Token', fmtShortTok(sumTok), 'accent', '全历史合计 · ' + all.length + ' 个账号', 'chart')}
      ${statCard('Key 已绑定', ready, ready === all.length && all.length ? 'ok' : (ready === 0 && all.length ? 'bad' : ''), '网关可调用', 'key')}
      ${statCard('缺 Key', all.length - ready, (all.length - ready) ? 'warn' : '', '需要绑定或创建', 'alert')}
      ${statCard('已设置密码', pwdSet, pwdSet < all.length ? 'accent' : 'ok', all.length ? (all.length - pwdSet) + ' 个未设置' : '—', 'key')}
      ${statCard('会话已过期', tokExpired, tokExpired ? 'bad' : '', (tokExpiring ? tokExpiring + ' 个 5 分钟内到期' : '无即将过期'), 'clock')}
      ${statCard('Team 额度合计', fmtMoney(teamTotal), teamTotal > 0 ? 'accent' : '', teamTotal > 0 ? 'Team 桥可用（信控剩余 + SophTeam 专用）' : '无 Team 专属额度', 'layers')}
      ${statCard('余额预警', alertCnt, alertCnt ? 'warn' : '', alertCnt ? 'API 可用余额 < 阈值' : '全部正常', 'money')}
    </div>
    <div class="box">
      <header>
        <h3>${S().user}账号与 API Key</h3>
        <span class="grow"></span>
        <button class="btn sm" data-act="acc-new">${S().plus}添加账号</button>
        <button class="btn sec sm" data-act="acc-reload">${S().refresh}刷新</button>
        <button class="btn sec sm" data-act="acc-refresh-all">${S().refresh}刷新全部余额</button>
        <button class="btn sec sm" data-act="acc-verify-all" title="逐个账号发一次最小推理请求，确认能否正常响应；401 / Key 被禁用 / 组织已停用等账号级失效会自动禁用并标注原因">${S().pulse}批量验活</button>
        <button class="btn sec sm" data-act="pwd-first-set-all" title="为尚无密码的账号自动设置随机密码并保存">${S().key}批量首次设置密码</button>
      </header>
      <div class="toolbar">
        <div class="search w-lg">${S().search}<input type="text" data-acc-q placeholder="搜索 uid / 昵称 / 手机 / 邮箱 / 组织 / Key 尾号 / 密码状态" value="${esc(st.q || '')}"></div>
        ${sel('data-acc-state', ACC_STATE_OPTS, st.state)}
        ${sel('data-acc-token', ACC_TOKEN_OPTS, st.token)}
        ${sel('data-acc-bal', ACC_BAL_OPTS, st.bal)}
        ${sel('data-acc-used', ACC_USAGE_OPTS, st.used)}
        ${sel('data-acc-act', ACC_ACTIVITY_OPTS, st.act)}
        ${sel('data-acc-pwd', ACC_PWD_OPTS, st.pwd)}
        <span class="grow"></span>
        <span class="hint" id="accCount">共 ${rows.length} / ${all.length} 个</span>
        <button class="btn ghost sm" data-act="acc-clear-filters">清空筛选</button>
      </div>
      <div id="accTable" class="acc-tbl">${clientTable(rows, cols, st, kw, { empty: all.length ? '没有匹配的账号' : '还没有账号，点击「添加账号」登录或导入', rowClick: true, rowKey: 'uid', colgroup: true })}</div>
    </div>
    <div class="notice">${S().info}<div>说明：外层列表接口只返回<code>打码后的 Key</code>（如 <code>scak****zRfA</code>），拿不到完整明文；完整 Key 只在<strong>创建那一次</strong>返回。所以本面板在账号详情里提供两条闭环路径：①「创建新 Key」自动写入账号文件；②把官方控制台创建 Key 时保存的明文「粘贴绑定」进来，验证通过后立即写入。</div></div>`;

  // 后台会用「用户中心资料」回填缺失的昵称/手机/邮箱；有缺失时稍后自动刷新列表一次。
  const missingProfile = all.some(a => !a.phone || !a.nickname || a.nickname === a.uid);
  if (missingProfile && !window.__accProfileRetry) {
    window.__accProfileRetry = setTimeout(() => {
      window.__accProfileRetry = null;
      if (currentView === 'accounts' && !document.querySelector('.acc-modal')) reloadCurrent();
    }, 4000);
  }
  root._accFilter = () => {
    const ti = root.querySelector('#accTable');
    if (ti) ti.innerHTML = clientTable(accFilter(all, st), cols, st, (st.q || '').toLowerCase(), { empty: '没有匹配的账号', rowClick: true, rowKey: 'uid', colgroup: true });
    const c = root.querySelector('#accCount'); if (c) c.textContent = '共 ' + accFilter(all, st).length + ' / ' + all.length + ' 个';
  };
  root._accClear = () => {
    st.q = ''; st.state = 'all'; st.token = 'all'; st.bal = 'all'; st.used = 'all'; st.act = 'all'; st.pwd = 'all'; st.page = 1;
    viewAccounts(root);
  };
}

let drawerUid = null;
async function openAccount(uid) {
  let a = (lastOverview && lastOverview.accounts || []).find(x => x.uid === uid);
  if (!a) {
    try {
      const d = await api('/panel/api/overview');
      lastOverview = d;
      a = (d.accounts || []).find(x => x.uid === uid);
    } catch (e) {}
  }
  if (!a) { toast('账号不在当前快照中，刷新后重试', 'err'); return; }
  drawerUid = uid;
  overlayDirty = false;
  __accUid = uid;
  __accTab = 'overview';
  await ensureModelsForSelfTest();
  openModalWide('账号详情', accountDrawerHTML(a), null, 'acc-modal');
  loadAccTabData();
}
// 弹窗里的自检要按能力挑模型：没进过「模型广场」时这里补拉一次。
async function ensureModelsForSelfTest() {
  if (__models && __models.length) return;
  try {
    const d = await api('/panel/api/models');
    __models = d.models || [];
  } catch (e) {}
}
/* 刷新账号详情弹窗：重拉 overview 后重绘，保留当前 Tab */
async function refreshDrawer(uid) {
  if (!drawerUid || drawerUid !== uid) return;
  try {
    const d = await api('/panel/api/overview');
    lastOverview = d;
    const a = (d.accounts || []).find(x => x.uid === uid);
    if (!a) { closeDrawer(); return; }
    __accUid = uid;
    const body = document.querySelector('.acc-modal .mbody');
    if (body) { body.innerHTML = accountDrawerHTML(a); } else { openModalWide('账号详情', accountDrawerHTML(a), null, 'acc-modal'); }
    loadAccTabData();
  } catch (e) { toast(e.message || String(e), 'err'); }
}

/* ── 账号自检 ─────────────────────────────────────────── */
const SELFTEST_KINDS = [
  ['text', '文本对话', '发一句「请回复 pong」，确认对话链路'],
  ['vision', '视觉理解', '上传一张纯色测试图，问模型是什么颜色'],
  ['reasoning', '推理 / 思考', '鸡兔同笼小题，开启 thinking 验证推理能力'],
  ['image', '生图', '文生图 1024×1024，返回图片字节数'],
];
// 自检默认模型：按类型挑一个目录里能力匹配的（找不到则留空）。
function selfTestDefaults() {
  const models = (__models || []).filter(m => (m.category || 'chat') === 'chat');
  const vision = models.find(m => m.supports_image) || models[0];
  const image = (__models || []).find(m => m.category === 'image' && m.available !== false && (m.id || '').includes('Seedream'))
    || (__models || []).find(m => m.category === 'image' && m.available !== false);
  return {
    text: models[0] ? models[0].upstream_key || models[0].id : '',
    vision: vision ? vision.upstream_key || vision.id : '',
    reasoning: vision ? vision.upstream_key || vision.id : '',
    image: image ? image.upstream_key || image.id : '',
  };
}
function selfTestModels(kind) {
  const list = (__models || []).filter(m => {
    const cat = m.category || 'chat';
    if (kind === 'image') return cat === 'image' && m.available !== false;
    if (kind === 'vision') return cat === 'chat' && m.supports_image;
    return cat === 'chat';
  }).map(m => m.upstream_key || m.id);
  const uniq = Array.from(new Set(list.filter(Boolean)));
  return uniq.length ? uniq : [];
}
function selfTestHTML(a) {
  const st = (window.__selfTest = window.__selfTest || { kind: 'text', model: '', prompt: '' });
  const defs = selfTestDefaults();
  if (!st.model || !selfTestModels(st.kind).includes(st.model)) st.model = defs[st.kind] || selfTestModels(st.kind)[0] || '';
  const opts = selfTestModels(st.kind);
  const kindOpts = SELFTEST_KINDS.map(k => `<option value="${k[0]}" ${st.kind === k[0] ? 'selected' : ''}>${esc(k[1])}</option>`).join('');
  const kindHint = (SELFTEST_KINDS.find(k => k[0] === st.kind) || SELFTEST_KINDS[0])[2];
  return `
    <div class="row" style="gap:8px">
      <select class="w-sm" data-st-kind ${a.key_state === 'ready' ? '' : 'disabled'}>${kindOpts}</select>
      <select class="grow" data-st-model ${a.key_state === 'ready' ? '' : 'disabled'} title="测试模型"><option value="">选择模型…</option>${opts.map(m => `<option value="${esc(m)}" ${st.model === m ? 'selected' : ''}>${esc(m)}</option>`).join('')}</select>
      <button class="btn sm" data-act="selftest-run" data-uid="${esc(a.uid)}" ${a.key_state === 'ready' ? '' : 'disabled'}>${S().pulse}运行自检</button>
    </div>
    <div class="hint" style="margin-top:6px">${esc(kindHint)}${a.key_state === 'ready' ? '' : ' · 该账号尚未绑定 Key，无法自检'}</div>
    <div id="selfTestResult" style="margin-top:10px"></div>`;
}
function selfTestResultHTML(r) {
  if (!r) return '';
  const ok = r.ok;
  const tag = ok ? '<span class="tag ok"><span class="p"></span>通过</span>' : '<span class="tag bad"><span class="p"></span>失败</span>';
  const rows = [
    ['类型', (SELFTEST_KINDS.find(k => k[0] === r.kind) || ['', r.kind || ''])[1]],
    ['模型', r.model || '—'],
    ['耗时', r.latency_ms != null ? fmtSec(r.latency_ms) : '—'],
    ['状态码', r.status ? String(r.status) : '—'],
  ];
  if (r.reply) rows.push(['回复', r.reply]);
  if (r.reasoning) rows.push(['思考', r.reasoning]);
  if (r.bytes) rows.push(['图片', fmtNum(r.bytes) + ' 字节']);
  const body = rows.map(x => `<div class="k">${esc(x[0])}</div><div class="v">${x[0] === '回复' || x[0] === '思考' ? `<span class="mono">${esc(x[1])}</span>` : esc(x[1])}</div>`).join('');
  return `<div class="notice ${ok ? 'ok' : 'warn'}" style="margin-bottom:8px">${ok ? S().check : S().alert}<div>${tag} ${esc(ok ? '自检通过' : (r.message || '自检失败'))}</div></div>
    <div class="kv">${body}</div>`;
}
async function runSelfTest(uid, btn) {
  const st = window.__selfTest || (window.__selfTest = { kind: 'text' });
  const box = $('selfTestResult');
  if (box) box.innerHTML = '<div class="empty"><span class="spin"></span><span>正在请求上游，可能需要几秒…</span></div>';
  if (btn) btn.disabled = true;
  try {
    const r = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/selftest', {
      method: 'POST', body: JSON.stringify({ kind: st.kind, model: st.model, prompt: st.prompt || '' }),
    });
    if (box) box.innerHTML = selfTestResultHTML(r);
  } catch (e) {
    if (box) box.innerHTML = `<div class="notice warn">${S().alert}<div>请求失败：${esc(e.message || String(e))}</div></div>`;
  } finally { if (btn) btn.disabled = false; }
}

const ACC_TABS = [
  ['overview', '概览'],
  ['selftest', '自检'],
  ['keys', 'Key 与项目'],
  ['billing', '账单流水'],
  ['profile', '资料'],
];
let __accTab = 'overview';
let __accUid = '';

// 更换/绑定 Key 的操作区（已绑定时收进 <details>，未绑定时直接展示）。
function keyChangeUI(a) {
  const uid = esc(a.uid);
  return `
    <div class="row" style="margin:10px 0">
      <button class="btn sm" data-act="key-create" data-uid="${uid}">${S().plus}创建新 Key 并绑定</button>
      <input class="grow mono" id="pasteKey" type="password" placeholder="或粘贴官方控制台创建的完整 Key" autocomplete="off">
      <button class="btn sec sm" data-act="key-paste" data-uid="${uid}">验证并绑定</button>
    </div>
    <div class="hint" style="margin-bottom:6px">列表中的 <code>scak****zRfA</code> 是上游打码值，<strong>不能</strong>直接粘贴；需要创建时返回的完整明文。</div>`;
}

function accountDrawerHTML(a) {
  const uid = esc(a.uid);
  const bal = a.balance;
  const usable = usableBalance(bal);
  const tab = __accTab;
  const tabBtn = ([k, t]) => `<button data-acctab="${k}" class="${tab === k ? 'on' : ''}">${esc(t)}</button>`;
  const overview = `
    <div class="stats" style="margin-bottom:14px">
      ${statCard('API 可用余额', bal ? fmtMoney(usable) : '—', (a.balance_alert ? 'bad' : (bal ? 'accent' : '')), bal ? `${balanceBreakdownText(bal)} · 阈值 ${fmtMoney(bal.balanceThreshold)}` : '未刷新', 'money')}
      ${statCard('累计用量', a.usage ? fmtNum(a.usage.requests) + ' 次' : '—', '', a.usage ? fmtShortTok(a.usage.total_tokens) + ' tok' + (a.usage_last_latency_ms ? ' · 最近 ' + fmtMs(a.usage_last_latency_ms) + ' ' + fmtRate(a.usage_last_tokens_per_second) : '') : '无记录', 'chart')}
      ${statCard('会话剩余', a.expires ? fmtDur(a.expires) : '—', (a.token_state === 'expired' ? 'bad' : a.token_state === 'expiring' ? 'warn' : 'ok'), a.expires ? '到期 ' + fmtTime(a.expires) : '', 'clock')}
      ${statCard('入库时间', a.created_at ? fmtDate(a.created_at) : '—', '', a.created_at ? fmtTime(a.created_at).slice(11) + ' 入库' : '', 'user')}
    </div>
    <div class="acc-card">
      <div class="t">${S().user}账号信息</div>
      <div class="acc-info-grid">
        <div class="kv">
          <div class="k">UID</div><div class="v mono">${esc(a.uid)}</div>
          ${a.disabled ? `<div class="k">状态</div><div class="v"><span class="tag bad"><span class="p"></span>禁用</span> <span class="hint">${esc(a.reason || '未记录原因')}</span></div>` : ''}
          <div class="k">手机</div><div class="v mono">${esc(a.phone || '—')}</div>
          <div class="k">组织 / 项目</div><div class="v mono">${esc(a.org_id || '—')} / ${esc(a.project_id || '—')}</div>
          <div class="k">网关 Key</div><div class="v">${keyTag(a)}</div>
        </div>
        <div class="kv">
          <div class="k">会话</div><div class="v">${tokenTag(a)} <span class="hint mono">${a.expires ? '到期 ' + esc(fmtTime(a.expires)) : ''}</span></div>
          <div class="k">续期凭证</div><div class="v mono">${a.refresh_expires ? esc(fmtTime(a.refresh_expires)) + ' <span class="hint">（' + esc(fmtDur(a.refresh_expires)) + ' 后失效）</span>' : '—'}</div>
          <div class="k">余额构成</div><div class="v mono">${bal ? balanceCompositionHTML(bal) : '—'}</div>
          <div class="k">最近使用</div><div class="v mono">${a.last_used_at ? esc(fmtTime(a.last_used_at)) : '—'}</div>
          <div class="k">最近成功</div><div class="v mono">${accLastOk(a) ? esc(fmtTime(accLastOk(a))) + ' <span class="hint">（' + esc(fmtAgo(accLastOk(a))) + '）</span>' : '—'}</div>
          ${a.last_error ? `<div class="k">最近错误</div><div class="v"><span class="hint">${esc(a.last_error)}</span>${a.last_error_at ? ' <span class="hint">（' + esc(fmtAgo(a.last_error_at)) + '）</span>' : ''}</div>` : ''}
          <div class="k">成功 / 失败</div><div class="v mono">${accOkCell(a)}${a.in_flight ? ' <span class="tag cyan">在途 ' + a.in_flight + '</span>' : ''}</div>
          <div class="k">支持模型</div><div class="v mono">${a.models_count ? esc(a.models_count) + ' 个' + (a.models_at ? ' <span class="hint">（' + esc(fmtAgo(a.models_at)) + '更新）</span>' : '') : '<span class="hint">未探测</span>'}</div>
        </div>
      </div>
    </div>
    <div class="acc-card">
      <div class="t">${S().gear}账号操作</div>
      <div class="acc-btns">
        <button class="btn sec sm" data-act="acc-refresh" data-uid="${uid}">${S().refresh}续期会话</button>
        <button class="btn sec sm" data-act="acc-bal" data-uid="${uid}">${S().money}刷新余额</button>
        <button class="btn sec sm" data-act="acc-models-refresh" data-uid="${uid}" title="拉取该账号可用模型清单（GET /v1/models）">${S().key}刷新模型</button>
        <button class="btn sec sm" data-act="acc-verify" data-uid="${uid}" title="发一次最小推理请求，确认该账号能否正常响应；账号级失效会自动禁用并标注原因">${S().pulse}验活</button>
        <button class="btn sec sm" data-act="${a.disabled ? 'acc-enable' : 'acc-disable'}" data-uid="${uid}">${a.disabled ? '启用账号' : '禁用账号'}</button>
        <button class="btn sec sm" data-act="acc-priority" data-on="${a.priority ? '0' : '1'}" data-uid="${uid}">${a.priority ? '取消优先消耗' : '设为优先消耗'}</button>
        ${a.cooling ? `<button class="btn sec sm" data-act="acc-clear" data-uid="${uid}">清除冷却</button>` : ''}
        <button class="btn sec sm" data-act="acc-invite" data-uid="${uid}">${S().gift}邀请奖励</button>
        <button class="btn sec sm" data-act="acc-deactivate" data-uid="${uid}">注销</button>
        <button class="btn sec sm" data-act="acc-restore" data-uid="${uid}">恢复</button>
      </div>
      <div class="acc-danger">
        <span class="hint">删除账号会同时删除 accounts/${uid}.json 文件，不可恢复</span>
        <span style="flex:1"></span>
        <button class="btn danger sm" data-act="acc-remove" data-uid="${uid}">${S().x}删除账号</button>
      </div>
    </div>`;

  const selftest = `
    <div class="acc-card">
      <div class="t">${S().pulse}账号自检</div>
      <div id="selfTestBox">${selfTestHTML(a)}</div>
    </div>
    <div class="acc-card">
      <div class="t">${S().info}说明</div>
      <div class="hint">自检会用该账号的网关 API Key 直接请求上游一次：文本/视觉/推理走 chat/completions，生图走 images/generations。结果只做展示，不计入用量统计。</div>
    </div>`;

  const keys = `
    <div class="acc-card">
      <div class="t">${S().key}API Key（项目）<span class="grow"></span><button class="btn ghost sm" data-act="keys-reload" data-uid="${uid}">${S().refresh}刷新</button></div>
      ${a.key_state === 'ready' ? `<div class="notice ok" style="margin-bottom:10px">${S().check}<div>网关正在使用：<code>${esc(a.api_key_hint || '')}</code>，可直接用于推理。下方列表中该 Key 已高亮并带操作。</div></div>`
        : `<div class="notice warn" style="margin-bottom:10px">${S().alert}<div>该账号尚未绑定可用的 API Key，推理请求会返回 <code>503 no_api_key</code>。</div></div>`}
      ${keyChangeUI(a)}
      <div id="keysBox"><div class="acc-empty-mini"><span class="spin"></span>正在加载 Key 列表…</div></div>
    </div>`;

  const billing = `
    <div class="acc-card">
      <div class="t">${S().bill}本月费用概览<span class="grow"></span><button class="btn ghost sm" data-act="acc-billing-detail" data-uid="${uid}">查看月度账单</button></div>
      <div id="billSumBox" class="hint">加载中…</div>
    </div>
    <div class="acc-card">
      <div class="t">${S().money}余额流水<span class="grow"></span><button class="btn ghost sm" data-act="bal-details" data-uid="${uid}">${S().refresh}刷新</button></div>
      <div id="balDetailsBox"><div class="acc-empty-mini"><span class="spin"></span>加载中…</div></div>
    </div>`;

  const profile = `
    <div class="acc-card">
      <div class="t">${S().key}账号密码<span class="grow"></span><span class="hint" id="pwdState">${a.has_password ? '已保存' : '未保存'}</span></div>
      <div class="row">
        <input class="grow mono" id="accPwdBox" type="password" readonly value="" placeholder="${a.has_password ? '已保存（点查看显示）' : '未保存密码'}" autocomplete="off" aria-label="账号密码">
        <button class="btn sec sm" data-act="pwd-reveal" data-uid="${uid}" data-shown="0">${S().key}查看</button>
        <button class="btn sec sm" data-act="pwd-copy" data-uid="${uid}">${S().copy}复制</button>
      </div>
      <div class="row" style="margin-top:8px">
        <input class="grow" id="accPwdInput" type="password" placeholder="输入账号登录密码后保存（仅本地记录）" autocomplete="new-password">
        <button class="btn sm" data-act="pwd-save" data-uid="${uid}">保存密码</button>
        <button class="btn sec sm" data-act="pwd-change" data-uid="${uid}" title="调上游修改/首次设置登录密码">修改密码</button>
        ${a.has_password ? `<button class="btn ghost sm" data-act="pwd-clear" data-uid="${uid}">清除</button>` : ''}
      </div>
      <div class="hint" style="margin-top:6px">密码明文保存在服务器 <code>accounts/${uid}.json</code> 的 <code>password</code> 字段，仅本面板可查看；请妥善保管。</div>
    </div>
    <div class="acc-card">
      <div class="t">${S().user}用户中心资料</div>
      <div id="meBox"><div class="acc-empty-mini"><span class="spin"></span>加载中…</div></div>
    </div>
    <div class="acc-card">
      <div class="t">${S().list}导出</div>
      <div class="row"><button class="btn sec sm" data-act="acc-json" data-uid="${uid}">${S().copy}显示账号 JSON</button><span class="hint">含敏感凭证（token / api_key），慎用</span></div>
      <pre id="accJsonBox" hidden></pre>
    </div>`;

  return `
    <div class="acc-hero">
      <div class="avatar">${esc((a.nickname || a.uid).slice(0, 1).toUpperCase())}</div>
      <div style="min-width:0">
        <div class="nm">${esc((a.nickname && a.nickname !== a.uid) ? a.nickname : a.uid)}</div>
        <div class="sub">UID ${esc(a.uid)}${a.phone ? ' · ' + esc(a.phone) : ''}${a.email ? ' · ' + esc(a.email) : ''} · 组织 ${esc(a.org_id || '—')} / 项目 ${esc(a.project_id || '—')}</div>
      </div>
      <div class="hero-actions">${acctStatusTag(a)} <button class="btn sec sm" data-act="acc-bal" data-uid="${uid}">${S().refresh}刷新余额</button></div>
    </div>
    <div class="acc-tabs">${ACC_TABS.map(tabBtn).join('')}</div>
    <div class="acc-tab-panel">
      ${tab === 'selftest' ? selftest : tab === 'keys' ? keys : tab === 'billing' ? billing : tab === 'profile' ? profile : overview}
    </div>`;
}
// 切换账号详情 tab：只重绘该 Tab 内容并按需拉数据。
function switchAccTab(k) {
  if (!__accUid) return;
  __accTab = k;
  const a = (lastOverview && lastOverview.accounts || []).find(x => x.uid === __accUid);
  if (!a) return;
  const body = document.querySelector('.acc-modal .mbody');
  if (!body) return;
  body.innerHTML = accountDrawerHTML(a);
  body.scrollTop = 0;
  loadAccTabData();
}
function loadAccTabData() {
  if (!__accUid) return;
  const uid = __accUid;
  if (!__accTab || __accTab === 'overview') return;
  if (__accTab === 'selftest') return; // 自检面板已内嵌
  if (__accTab === 'keys') { loadAccountKeys(uid); return; }
  if (__accTab === 'billing') { loadAccountBillingSum(uid); loadBalanceDetails(uid); return; }
  if (__accTab === 'profile') { loadAccountMe(uid); return; }
}
// 概览 Tab 的日期短格式：MM-DD
function fmtDate(s) {
  if (!s) return '—';
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const p = n => String(n).padStart(2, '0');
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate());
}

// keyQuotaTag 把上游 Key 的配额字段渲染成简短标签：无限制 / 周期 + 已用/限额 + 百分比。
function keyQuotaTag(k) {
  const type = (k.quotaType || '').toUpperCase();
  const period = { MONTH: '月', WEEK: '周', DAY: '日', ONCE: '一次性' }[type] || '';
  const limit = +k.quotaLimit || 0;
  const used = +k.usedAmount || 0;
  const pct = +k.usagePercent || 0;
  if (!type || type === 'UNLIMITED' || limit <= 0) {
    return `<span class="tag">${period ? period + '配额' : '无限制'}</span>` + (used ? `<div class="hint mono">已用 ${fmtNum(used)}</div>` : '');
  }
  const pctTxt = pct > 0 ? pct.toFixed(1) + '%' : (limit > 0 ? (used / limit * 100).toFixed(1) + '%' : '');
  const cls = pct >= 90 ? 'bad' : pct >= 70 ? 'warn' : '';
  return `<span class="tag ${cls}">${esc(period || type)}配额 ${fmtNum(used)} / ${fmtNum(limit)}</span><div class="hint mono">${esc(pctTxt)}</div>` + (k.quotaEffectiveFrom ? `<div class="hint mono">生效 ${esc(fmtTimeShort(k.quotaEffectiveFrom))}</div>` : '');
}

async function loadAccountKeys(uid) {
  const box = $('keysBox');
  if (!box) return;
  try {
    const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/keys');
    const ks = d.keys || [];
    if (!ks.length) { box.innerHTML = `<div class="empty">${S().empty}<span>该项目下暂无上游 API Key</span></div>`; return; }
    const row = (k) => {
      const local = !!k.has_local;
      const gw = !!k.in_gateway;
      const hint = k.apikey || '';
      const pending = k.status && String(k.status).toUpperCase() !== 'ENABLED'
        ? `<span class="tag">${esc(k.status)}</span>`
        : '<span class="tag ok">启用</span>';
      const quota = keyQuotaTag(k);
      const parts = [];
      if (local) {
        if (gw) {
          parts.push(`<input class="gw-key-input mono" type="password" readonly value="${esc(k.apikey || '')}" autocomplete="off" aria-label="完整 Key">`);
        }
        parts.push(`<button class="btn sec sm" data-act="key-reveal" data-uid="${esc(uid)}" data-hint="${esc(hint)}" data-shown="0">${S().key}查看</button>`);
        parts.push(`<button class="btn sec sm" data-act="key-copy" data-uid="${esc(uid)}" data-hint="${esc(hint)}">${S().copy}复制</button>`);
        parts.push(`<button class="btn sec sm" data-act="key-test" data-uid="${esc(uid)}" data-hint="${esc(hint)}">${S().pulse}测试</button>`);
        if (!gw) {
          parts.push(`<button class="btn sec sm" data-act="key-use" data-uid="${esc(uid)}" data-hint="${esc(hint)}">设为在用</button>`);
          parts.push(`<button class="btn ghost sm" data-act="key-forget" data-uid="${esc(uid)}" data-hint="${esc(hint)}">移除记录</button>`);
        } else {
          parts.push(`<button class="btn ghost sm" data-act="key-clear" data-uid="${esc(uid)}">解绑</button>`);
        }
      }
      // 上游 Key 都能从面板删除（DELETE /api/projects/apikey/{id}）；网关在用的那把禁止删，需先切换/解绑。
      if (!gw && k.id) {
        parts.push(`<button class="btn ghost sm danger" data-act="key-delete" data-uid="${esc(uid)}" data-id="${esc(k.id)}" data-hint="${esc(hint)}" title="从上游删除这把 API Key">${S().trash}删除</button>`);
      }
      const ops = parts.length ? `<div class="gw-ops">${parts.join('')}</div>` : '<span class="hint">—</span>';
      const badge = gw ? ' <span class="tag ok"><span class="p"></span>网关在用</span>'
        : local ? ' <span class="tag accent">本地已保存</span>' : '';
      return `<tr class="${gw ? 'gw-row' : ''}">
        <td><b class="mono">${esc(k.apikey || '—')}</b>${badge}<div class="hint">${esc(k.name || '—')} · #${esc(k.id || '')}</div><div class="hint mono">建于 ${esc(fmtTimeShort(k.createdAt))}</div></td>
        <td>${pending}</td>
        <td>${quota}</td>
        <td class="mono hint">${k.lastUsedAt ? esc(fmtTimeShort(k.lastUsedAt)) : '—'}</td>
        <td>${ops}</td></tr>`;
    };
    box.innerHTML = `<div class="tbl-wrap"><table><thead><tr><th>Key（打码）</th><th>状态</th><th>额度</th><th>最近使用</th><th>网关操作</th></tr></thead><tbody>${ks.map(row).join('')}</tbody></table></div>
      <div class="hint" style="margin-top:8px">共 ${ks.length} 把 · 项目 ${esc(d.project_id || '')} · 本地已保存的 Key 可查看明文；上游只返回打码值</div>`;
  } catch (e) {
    box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`;
  }
}

async function loadAccountBillingSum(uid) {
  const box = $('billSumBox');
  if (!box) return;
  try {
    const now = new Date();
    const end = now.getFullYear() + '-' + String(now.getMonth() + 1).padStart(2, '0') + '-' + String(now.getDate()).padStart(2, '0');
    const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/billing?begin=' + end.slice(0, 8) + '01&end=' + end);
    const b = d.billing || {};
    box.innerHTML = `<div class="stats acc-stats-3">${statCard('本月费用', fmtMoney(b.currentMonthFee), 'accent', b.currentMonthDaysRange || '', 'money')}${statCard('预测月末', fmtMoney(b.estimateMonthFee), '', '', 'chart')}${statCard('项目数', (b.projects || []).length, '', '', 'layers')}</div>`;
  } catch (e) { box.textContent = '加载失败：' + (e.message || ''); }
}

async function loadAccountMe(uid) {
  const box = $('meBox');
  if (!box) return;
  try {
    const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/me');
    const me = d.me || {};
    const yn = v => (v === '1' || v === 1 || v === true) ? '<span class="tag ok">已绑定</span>' : '<span class="tag">未绑定</span>';
    box.innerHTML = `<div class="kv">
      <div class="k">姓名</div><div class="v">${esc(me.name || '—')}</div>
      <div class="k">手机</div><div class="v mono">${esc(me.phoneNumber || '—')}</div>
      <div class="k">邮箱</div><div class="v mono">${esc(me.email || '—')}</div>
      <div class="k">微信 / 支付宝</div><div class="v">${yn(me.wechatBindFlag)} ${me.wechatNickname ? '<span class="hint">' + esc(me.wechatNickname) + '</span>' : ''} ${yn(me.alipayBindFlag)} ${me.alipayNickname ? '<span class="hint">' + esc(me.alipayNickname) + '</span>' : ''}</div>
      <div class="k">实名认证</div><div class="v">${me.certificationUuid ? '<span class="tag ok">已认证</span>' : '<span class="tag warn">未认证</span>'}</div>
      <div class="k">登录密码</div><div class="v">${me.hasPassword ? '<span class="tag ok">已设置</span>' : '<span class="tag">未设置</span>'}${me.dualPasswordEnabled ? ' <span class="tag accent">双因子保护</span>' : ''}</div>
      <div class="k">注册时间</div><div class="v mono">${esc(fmtTime(me.createdAt))}</div>
    </div>`;
  } catch (e) { box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`; }
}
async function loadBalanceDetails(uid, boxId, size) {
  const box = $(boxId || 'balDetailsBox');
  if (!box) return;
  try {
    const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/balance/details?page=1&size=' + (size || 8));
    const list = d.list || [];
    if (!list.length) { box.innerHTML = '<div class="empty">' + S().empty + '<span>暂无余额流水</span></div>'; return; }
    const label = { 'user-recharge': '用户充值', deduction: '用量扣减', 'system-gift': '系统赠送', 'system-adjust': '系统调整', 'prepaid-card-recharge': '充值卡充值' };
    box.innerHTML = `<div class="tbl-wrap"><table><thead><tr><th>时间</th><th>类型</th><th class="right">变动</th><th class="right">余额</th><th>备注</th></tr></thead><tbody>${list.map(x => {
      const neg = x.changeType === 'system-adjust';
      const amt = Number(x.changeAmount || 0);
      const st = Number(x.sophteamOnlyBalance || 0);
      // 上游「邀请赠金转为 SophTeam 专用」这类重分类流水：changeAmount=0，只有 sophteamOnlyBalance 有值。
      const reclass = st > 0 && amt === 0;
      const amtHTML = reclass
        ? `<span class="tag warn">转入 SophTeam 专用 ${fmtMoney(st)}</span>`
        : `<span style="color:${neg ? 'var(--bad)' : 'var(--ok)'}">${neg ? '-' : '+'}${fmtMoney(amt)}</span>`;
      const balHTML = fmtMoney(x.currentBalance) + (reclass ? `<div class="hint">另有专用 ${fmtMoney(st)}</div>` : '');
      return `<tr><td class="mono hint">${esc(fmtTime(x.createdAt))}</td><td><span class="tag ${x.changeType === 'deduction' ? 'warn' : 'accent'}">${esc(label[x.changeType] || x.changeType || '—')}</span></td><td class="mono right">${amtHTML}</td><td class="mono right">${balHTML}</td><td class="hint">${esc(x.des || '')}</td></tr>`;
    }).join('')}</tbody></table></div><div class="hint" style="margin-top:6px">共 ${d.total ?? list.length} 条${d.pages > 1 ? '，第 1 / ' + d.pages + ' 页' : ''}</div>`;
  } catch (e) { box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`; }
}

/* 账号/Key 操作 */
async function accountAction(act, uid, btn) {
  const base = '/panel/api/accounts/' + encodeURIComponent(uid);
  switch (act) {
    case 'acc-bal': {
      const r = await api(base + '/balance', { method: 'POST' });
      toast('API 可用余额：' + fmtMoney(usableBalance(r.balance)), 'ok');
      if (drawerUid === uid) { markOverlayDirty(); await refreshDrawer(uid); } else reloadCurrent();
      return;
    }
    case 'acc-refresh': await api(base + '/refresh', { method: 'POST' }); toast('会话已续期', 'ok'); break;
    case 'acc-disable': await api(base + '/disable', { method: 'POST' }); toast('已禁用', 'ok'); if (drawerUid === uid) { markOverlayDirty(); await refreshDrawer(uid); } else reloadCurrent(); return;
    case 'acc-enable': await api(base + '/enable', { method: 'POST' }); toast('已启用', 'ok'); if (drawerUid === uid) { markOverlayDirty(); await refreshDrawer(uid); } else reloadCurrent(); return;
    case 'acc-clear': await api(base + '/clear-cooldown', { method: 'POST' }); toast('已清除冷却', 'ok'); break;
    case 'acc-models-refresh': {
      const r = await api(base + '/models/refresh', { method: 'POST' });
      toast('该账号支持 ' + (r.count || 0) + ' 个模型', 'ok');
      await refreshDrawer(uid);
      return;
    }
    case 'acc-priority': {
      const on = btn ? btn.dataset.on === '1' : true;
      await api(base + '/priority', { method: 'POST', body: JSON.stringify({ on }) });
      toast(on ? '已设为优先消耗' : '已取消优先消耗', 'ok');
      if (drawerUid === uid) { markOverlayDirty(); await refreshDrawer(uid); } else reloadCurrent();
      return;
    }
    case 'acc-remove': {
      if (!(await confirmModal('删除账号', '确认删除账号 ' + uid + '？会同时删除 accounts/' + uid + '.json 文件，不可恢复。', '删除', true))) { await refreshDrawer(uid); return; }
      await api(base + '/remove', { method: 'POST' }); toast('已删除', 'ok'); overlayDirty = false; closeDrawer(); reloadCurrent(); return;
    }
    case 'acc-deactivate': {
      if (!(await confirmModal('注销账号', '确认注销账号 ' + uid + '？30 天内重新登录官方客户端可恢复。', '注销', true))) { await refreshDrawer(uid); return; }
      await api(base + '/deactivate', { method: 'POST', body: JSON.stringify({ confirm: true }) }); toast('已提交注销', 'ok'); break;
    }
    case 'acc-restore': await api(base + '/restore', { method: 'POST' }); toast('已恢复账号', 'ok'); break;
    case 'acc-json': {
      const r = await api(base + '/json');
      const box = $('accJsonBox');
      if (box) { box.hidden = false; box.textContent = JSON.stringify(r.json, null, 2); }
      return;
    }
    case 'key-create': {
      // 重建会删光旧 Key，需二次确认；请求期间禁用按钮防重复触发。
      if (!(await confirmModal('重建 API Key', '确认重建该账号的 API Key？会先删除上游项目下所有旧 Key，再创建一把新 Key 并绑定，期间网关暂不可用。', '重建', true))) return;
      if (btn) btn.disabled = true;
      let r;
      try { r = await api(base + '/key', { method: 'POST' }); }
      finally { if (btn) btn.disabled = false; }
      if (r && r.sudu_required) { showReauth(uid, r.message); return; }
      if (r && r.api_key) {
        let copied = false;
        copied = await copyText(r.api_key);
        const d = r.deleted ? '已删除旧 Key ' + r.deleted + ' 把，' : '';
        const f = r.delete_failed ? '旧 Key 删除失败 ' + r.delete_failed + ' 把（已保留），' : '';
        if (r.reused) toast(d + '新 Key 创建失败，已复用本地旧 Key（' + (copied ? '已复制到剪贴板' : '仍可用') + '）', 'warn');
        else toast(d + f + (copied ? '新 Key 已创建并绑定，完整 Key 已复制到剪贴板' : '新 Key 已创建并绑定'), 'ok');
      }
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'key-paste': {
      const inp = $('pasteKey'); const val = (inp && inp.value || '').trim();
      if (!val) { toast('请粘贴完整 Key', 'err'); return; }
      const r = await api(base + '/key', { method: 'PUT', body: JSON.stringify({ api_key: val }) });
      if (!r.ok) { toast(r.error || 'Key 验证未通过', 'err'); return; }
      toast('Key 验证通过并已绑定', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'key-test': {
      const hint = btn.dataset.hint || '';
      const r = await api(base + '/key/test' + (hint ? '?hint=' + encodeURIComponent(hint) : ''), { method: 'POST' });
      toast(r.ok ? 'Key 有效（HTTP ' + r.status + '）' : 'Key 无效：' + (r.status || '') + ' ' + (r.message || ''), r.ok ? 'ok' : 'err');
      return;
    }
    case 'key-reveal': {
      // 行内（网关行）用输入框；非网关行用 toast 展示明文。
      const inp = btn.closest('tr') && btn.closest('tr').querySelector('.gw-key-input');
      const hint = btn.dataset.hint || '';
      const shown = btn.dataset.shown === '1';
      if (shown) {
        if (inp) { inp.type = 'password'; inp.value = btn.dataset.hint || ''; }
        btn.dataset.shown = '0'; btn.innerHTML = S().key + '查看'; return;
      }
      const r = await api(base + '/key' + (hint ? '?hint=' + encodeURIComponent(hint) : ''));
      if (!r.api_key) { toast('该 Key 没有本地明文', 'err'); return; }
      if (inp) { inp.type = 'text'; inp.value = r.api_key; }
      btn.dataset.shown = '1'; btn.dataset.hint = r.api_key_hint || '';
      btn.innerHTML = S().key + '隐藏';
      if (!inp) toast('完整 Key：' + r.api_key, 'ok');
      return;
    }
    case 'key-copy': {
      const hint = btn.dataset.hint || '';
      const r = await api(base + '/key' + (hint ? '?hint=' + encodeURIComponent(hint) : ''));
      if (!r.api_key) { toast('该 Key 没有本地明文', 'err'); return; }
      if (await copyText(r.api_key)) toast('完整 Key 已复制到剪贴板', 'ok');
      else toast('复制失败，请点「查看」后手动复制', 'err');
      return;
    }
    case 'pwd-reveal': {
      const inp = $('accPwdBox');
      if (!inp) return;
      const shown = btn.dataset.shown === '1';
      if (shown) { inp.type = 'password'; inp.value = ''; btn.dataset.shown = '0'; btn.innerHTML = S().key + '查看'; return; }
      const r = await api(base + '/password');
      if (!r.password) { toast('尚未保存密码', 'err'); return; }
      inp.type = 'text'; inp.value = r.password; btn.dataset.shown = '1'; btn.innerHTML = S().key + '隐藏';
      return;
    }
    case 'pwd-copy': {
      const r = await api(base + '/password');
      if (!r.password) { toast('尚未保存密码', 'err'); return; }
      if (await copyText(r.password)) toast('账号密码已复制到剪贴板', 'ok');
      else toast('复制失败，请点「查看」后手动复制', 'err');
      return;
    }
    case 'pwd-save': {
      const inp = $('accPwdInput'); const v = inp ? inp.value.trim() : '';
      if (!v) { toast('请输入密码', 'err'); return; }
      await api(base + '/password', { method: 'PUT', body: JSON.stringify({ password: v }) });
      toast('密码已保存', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'pwd-change': {
      const ok = await confirmModal('修改登录密码', '将调用上游修改该账号的登录密码；「旧密码」填账号当前密码，首次设置（账号尚无密码）请留空。修改成功后新密码会写入账号文件。', '继续', true);
      if (!ok) { await refreshDrawer(uid); return; }
      const oldPw = await promptModal('修改登录密码', '请输入旧密码（首次设置/账号尚无密码时留空即可）', '旧密码（可留空）', '');
      if (oldPw === null) { await refreshDrawer(uid); return; }
      const newPw = await promptModal('设置新密码', '8–20 位，且同时包含字母和数字', '新密码', '');
      if (!newPw) { await refreshDrawer(uid); return; }
      if (!/^(?=.*[A-Za-z])(?=.*\d).{8,20}$/.test(newPw.trim())) { toast('新密码需为 8–20 位，且同时包含字母和数字', 'err'); await refreshDrawer(uid); return; }
      const r = await api(base + '/password/change', { method: 'POST', body: JSON.stringify({ old_password: (oldPw || '').trim(), new_password: newPw.trim() }) });
      if (!r.ok) { toast(r.error || '修改密码失败', 'err'); await refreshDrawer(uid); return; }
      toast('密码已修改并保存到账号文件', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'pwd-eye': {
      // 已设置 → 点 eye 查看密码（明文短暂展示在 toast 并复制到剪贴板）；再次点击不重复弹（toast 自动消失）。
      const r = await api(base + '/password');
      if (!r.password) { toast('本地未保存密码明文（上游已设置但非面板写入）', 'err'); return; }
      const copied = await copyText(r.password);
      toast((copied ? '已复制到剪贴板：' : '密码：') + r.password, 'ok');
      return;
    }
    case 'pwd-set-random': {
      // 未设置 → 一键调上游首次设置随机密码并保存
      const pv = await runBatchTask('/panel/api/password/first-set-all', JSON.stringify({ uids: [uid] }), '设置随机密码');
      if (!pv) return; // 取消/收起/失败：进度区已展示错误
      const row = (pv.results || [])[0] || {};
      if (row.skipped) { toast('跳过：' + (row.message || '已有密码'), 'warn'); }
      else if (row.ok) { toast('已设置随机密码并保存：' + (row.message || ''), 'ok'); }
      else { toast('失败：' + (row.message || '未知错误'), 'err'); }
      await refreshDrawer(uid);
      reloadCurrent();
      return;
    }
    case 'pwd-first-set-all': {
      const pv = await runBatchTask('/panel/api/password/first-set-all', '{}', '批量首次设置密码');
      if (!pv) return;
      toast('完成：成功 ' + (pv.ok ?? 0) + ' / 跳过 ' + (pv.skipped ?? 0) + ' / 失败 ' + (pv.failed ?? 0), (pv.failed ? 'warn' : 'ok'));
      reloadCurrent();
      return;
    }
    case 'pwd-clear': {
      if (!(await confirmModal('清除密码', '清除本地保存的账号登录密码，确认继续？', '清除', true))) return;
      await api(base + '/password', { method: 'DELETE' });
      toast('密码已清除', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'key-use': {
      const hint = btn.dataset.hint || '';
      await api(base + '/key/use?hint=' + encodeURIComponent(hint), { method: 'POST', body: '{}' });
      toast('已切换网关使用的 Key', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'key-forget': {
      const hint = btn.dataset.hint || '';
      if (!(await confirmModal('移除本地记录', '只删除本地保存的明文记录，不会删除上游 Key，确认继续？', '移除', true))) return;
      await api(base + '/key/record?hint=' + encodeURIComponent(hint), { method: 'DELETE' });
      toast('已移除本地记录', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'key-delete': {
      const id = btn.dataset.id || '';
      const hint = btn.dataset.hint || '';
      if (!id) { toast('缺少 Key id', 'err'); return; }
      if (!(await confirmModal('删除上游 API Key', '确认从上游删除这把 API Key（' + (hint || ('#' + id)) + '）？删除后不可恢复；本地保存的记录也会一并清除。', '删除', true))) return;
      const r = await api(base + '/keys/' + encodeURIComponent(id), { method: 'DELETE' });
      if (r && r.sudu_required) {
        openReauthModal(uid, r.message || '删除 API Key 需要先验证身份', {
          title: '验证身份并删除 API Key', action: 'delete-key', uid: uid, id: id,
        });
        return;
      }
      toast('已从上游删除 API Key', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'key-clear': {
      if (!(await confirmModal('解除绑定', '只清除服务器里保存的 Key，不会删除上游的 Key。解除后该账号无法用于推理，确认继续？', '解除', true))) { await refreshDrawer(uid); return; }
      await api(base + '/key', { method: 'DELETE' }); toast('已解除绑定', 'ok');
      markOverlayDirty();
      await refreshDrawer(uid);
      return;
    }
    case 'keys-reload': await loadAccountKeys(uid); return;
    case 'bal-details': await loadBalanceDetails(uid); return;
    case 'acc-billing-detail': QS.billing = Object.assign(qs('billing', {}), { uid }); overlayDirty = false; closeOverlay(); drawerUid = null; switchView('billing'); return;
  }
  // 其余账号级动作：刷新账号详情弹窗 + 当前列表
  if (drawerUid === uid) { markOverlayDirty(); await refreshDrawer(uid); }
  else reloadCurrent();
}

// 二次验证弹窗：创建/删除 API Key 遇 SUDO_REQUIRED 时打开。
// 官网发码必须过阿里云人机验证（/api/sys/re-auth/code 带 captchaVerifyParam），面板里发不了码；
// 所以 OTP 方式给「打开官网获取验证码」的跳转，用户在官网拿码后回填，提交后直接验证并继续操作。
// opts: {title, submitText, action:'create-key'|'delete-key', uid, id, msg}
const SOPHNET_OVERVIEW_URL = 'https://www.sophnet.com/organization/overview';
function showReauth(uid, msg) { openReauthModal(uid, msg); }

function openReauthModal(uid, msg, opts) {
  opts = opts || {};
  window.__reauthAction = Object.assign({ action: 'create-key', uid: uid, id: '' }, opts);
  const root = $('overlayRoot');
  root.innerHTML = `<div class="modal-wrap" data-ovl>
    <div class="modal modal-wide reauth-modal">
      <div class="mhead"><h3>${S().shield}${esc(opts.title || '验证身份并创建 API Key')}</h3><span style="flex:1"></span><button class="icon-btn" data-ovl-close aria-label="关闭">${S().x}</button></div>
      <div class="mbody" id="reauthModalBody">
        <div class="notice warn">${S().alert}<div>${esc(msg || 'SophNet 要求先验证身份才能创建 API Key')}</div></div>
        <div class="empty" style="margin-top:16px"><span class="spin"></span><span>查询可用的验证方式…</span></div>
      </div>
    </div></div>`;
  reauthLoadOptions(uid, msg);
}

async function reauthLoadOptions(uid, msg) {
  const body = $('reauthModalBody');
  if (!body) return;
  const ra = window.__reauthAction || {};
  const submitting = ra.action === 'delete-key' ? '验证并删除 Key' : '验证并创建 Key';
  try {
    const opt = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/reauth/options');
    const modes = [];
    if (opt.phoneAvailable !== false) modes.push({ method: 'OTP', channel: 'PHONE', label: '短信验证码', target: opt.maskedPhone || '' });
    if (opt.emailAvailable) modes.push({ method: 'OTP', channel: 'EMAIL', label: '邮箱验证码', target: opt.maskedEmail || '' });
    if (opt.passwordAvailable) modes.push({ method: 'PASSWORD', channel: '', label: '登录密码', target: '' });
    if (!modes.length) {
      body.innerHTML = `<div class="notice warn">${S().alert}<div>该账号没有可用的二次验证方式：${esc(JSON.stringify(opt))}</div></div>`;
      return;
    }
    window.__reauthModes = modes;

    const hasPwd = modes.some(m => m.method === 'PASSWORD');
    const hasOtp = modes.some(m => m.method === 'OTP');
    const modeSel = modes.length > 1
      ? `<div class="field"><label>验证方式</label><select id="reauthMode">${modes.map((m, i) => `<option value="${i}">${esc(m.label)}${m.target ? '（' + esc(m.target) + '）' : ''}</option>`).join('')}</select></div>`
      : '';
    const notes = [];
    if (hasOtp) notes.push(`<div class="notice" style="margin-top:12px">${S().info}<div><b>验证码怎么获取：</b>点下方「打开官网获取验证码」→ 在官网弹出的「验证身份」里点获取验证码（需完成人机验证），收到短信/邮件后回到这里填入。<br>验证码 5 分钟内有效，请不要重复点击获取。</div></div>`);
    const afterText = ra.action === 'delete-key' ? '验证通过后会自动从上游删除该 Key。' : '验证通过后会先删除该账号下所有旧 Key，再创建新 Key 并绑定到该账号。';
    body.innerHTML = `
      <div class="notice warn">${S().alert}<div>${esc(msg || 'SophNet 要求先验证身份才能创建 API Key')}。${afterText}</div></div>
      ${modeSel}
      <div class="field" id="reauthInputField"><label id="reauthInputLabel">验证码</label><input id="reauthCode" type="text" autocomplete="one-time-code" placeholder="输入验证码"></div>
      ${hasOtp ? `<div class="row" style="margin-top:4px"><a class="btn sec sm" href="${SOPHNET_OVERVIEW_URL}" target="_blank" rel="noopener">${S().layers}打开官网获取验证码</a><span class="hint" id="reauthTarget"></span></div>` : ''}
      <div class="acts">
        <button class="btn sec" data-ovl-close>取消</button>
        <button class="btn" data-act="reauth-verify" data-uid="${esc(uid)}" id="reauthSubmit">${esc(submitting)}</button>
      </div>
      ${notes.join('')}`;
    const syncMode = () => {
      const msel = $('reauthMode');
      const m = modes[msel ? +msel.value : 0] || modes[0];
      const lbl = $('reauthInputLabel'), inp = $('reauthCode'), tgt = $('reauthTarget');
      if (lbl) lbl.textContent = m.method === 'PASSWORD' ? '登录密码' : (m.label || '验证码');
      if (inp) { inp.type = m.method === 'PASSWORD' ? 'password' : 'text'; inp.placeholder = m.method === 'PASSWORD' ? '输入账号登录密码' : '输入收到的验证码'; inp.value = ''; }
      if (tgt) tgt.textContent = m.target ? '发送至 ' + m.target : '';
    };
    syncMode();
    const msel = $('reauthMode');
    if (msel) msel.addEventListener('change', syncMode);
    setTimeout(() => { const i = $('reauthCode'); if (i) i.focus(); }, 30);
  } catch (e) {
    body.innerHTML = `<div class="notice warn">${S().alert}<div>查询验证方式失败：${esc(e.message || String(e))}</div></div>`;
  }
}

async function reauthVerify(uid) {
  const ra = window.__reauthAction || {};
  const modes = window.__reauthModes || [{ method: 'OTP', channel: 'PHONE' }];
  const sel = $('reauthMode');
  const m = modes[sel ? +sel.value : 0] || modes[0];
  const val = ($('reauthCode') && $('reauthCode').value || '').trim();
  if (!val) { toast(m.method === 'PASSWORD' ? '请填登录密码' : '请填验证码', 'err'); return; }
  const body = m.method === 'PASSWORD' ? { method: 'PASSWORD', password: val } : { method: 'OTP', channel: m.channel, code: val };
  const btn = $('reauthSubmit');
  const label = btn ? btn.textContent : '';
  if (btn) { btn.disabled = true; btn.textContent = '验证中…'; }
  try {
    // 一步完成：verify + 继续操作（创建/绑定 Key 或删除上游 Key）。
    const path = ra.action === 'delete-key'
      ? '/panel/api/accounts/' + encodeURIComponent(uid) + '/keys/' + encodeURIComponent(ra.id || '') + '/with-reauth'
      : '/panel/api/accounts/' + encodeURIComponent(uid) + '/key/with-reauth';
    const r = await api(path, { method: 'POST', body: JSON.stringify(body) });
    if (r && r.sudu_required) { toast(r.message || '验证已提交，但操作仍需重新验证', 'err'); return; }
    if (ra.action === 'delete-key') {
      toast('验证通过，API Key 已从上游删除', 'ok');
    } else if (r && r.api_key) {
      const copied = await copyText(r.api_key);
      const d = r && r.deleted ? '已删除旧 Key ' + r.deleted + ' 把，' : '';
      const f = r && r.delete_failed ? '旧 Key 删除失败 ' + r.delete_failed + ' 把（已保留），' : '';
      if (r && r.reused) toast('验证通过，' + d + '新 Key 创建失败，已复用本地旧 Key', 'warn');
      else toast('验证通过，' + d + f + (copied ? '新 Key 已创建并绑定，明文已复制到剪贴板' : '新 Key 已创建并绑定'), 'ok');
    }
    window.__reauthModes = null;
    window.__reauthAction = null;
    closeOverlay();
    // 回到账号详情并刷新（refreshDrawer 会保持当前 tab）
    markOverlayDirty();
    await refreshDrawer(drawerUid || uid);
  } catch (e) {
    // 删了部分旧 Key 后出错时，同步账号详情状态（网关绑定可能已被解除）。
    toast(e.message || '验证失败', 'err');
    if (ra.action !== 'delete-key') await refreshDrawer(drawerUid || uid);
  } finally {
    if (btn) { btn.disabled = false; btn.textContent = label || '验证并创建 Key'; }
  }
}

/* ── 添加账号弹层 ─────────────────────────────────────── */
function openAddAccount() {
  const tabs = [
    ['device', '设备授权'],
    ['import', '导入 JSON'],
  ];
  window.__addTab = { tab: 'device' };
  const render = () => {
    const t = (window.__addTab && window.__addTab.tab) || 'device';
    const body = t === 'import' ? `
      <div class="field"><label>账号 JSON</label><textarea id="importJson" placeholder='粘贴账号 JSON（含 token / refreshToken / uid，可选 api_key）或 {"json":"..."}'></textarea></div>
      <div class="hint" style="margin-bottom:10px">一个账号一个文件：<code>accounts/&lt;uid&gt;.json</code></div>
      <div class="acts"><button class="btn sec" data-ovl-close>取消</button><button class="btn" data-act="add-import">导入并保存</button></div>`
    : `
      <div class="notice">${S().shield}<div><b>设备授权登录</b>（推荐，无需验证码）：点下方「开始设备授权」→ 打开 <code>https://sophnet.com/authorize.html</code> → 输入下方显示的验证码并确认 → 自动完成登录并保存账号。</div></div>
      <div class="row" style="margin-bottom:12px"><button class="btn" data-act="add-device">${S().shield}开始设备授权</button></div>
      <div id="deviceHint" class="hint"></div>
      <div class="acts"><button class="btn sec" data-ovl-close>关闭</button></div>`;
    const root = $('overlayRoot');
    root.innerHTML = `<div class="modal-wrap" data-ovl>
      <div class="modal modal-wide">
        <div class="mhead"><h3>${S().user}添加账号</h3><span style="flex:1"></span><button class="icon-btn" data-ovl-close aria-label="关闭">${S().x}</button></div>
        <div class="mbody">
          <div class="tabs">${tabs.map(x => `<button data-add-tab="${x[0]}" class="${x[0] === t ? 'on' : ''}">${x[1]}</button>`).join('')}</div>
          ${body}
        </div>
      </div></div>`;
    const focusEl = t === 'import' ? $('importJson') : null;
    if (focusEl) setTimeout(() => focusEl.focus(), 30);
  };
  render();
  window.__addRender = render;
}
async function addAccountAction(act) {
  if (act === 'add-import') {
    const raw = $('importJson').value.trim();
    if (!raw) { toast('请粘贴账号 JSON', 'err'); return; }
    const r = await api('/panel/api/accounts/import', { method: 'POST', body: raw });
    toast('导入成功：' + (r.nickname || r.uid), 'ok'); closeOverlay(); await loadView(currentView);
  } else if (act === 'add-device') {
    const hint = $('deviceHint');
    hint.innerHTML = '<span class="spin"></span>';
    try {
      const da = await api('/panel/api/login/device/start', { method: 'POST', body: '{}' });
      const link = da.verification_uri_complete || da.verification_uri || '';
      hint.innerHTML = `<div>打开 <a href="${esc(link)}" target="_blank" rel="noopener" style="color:var(--accent)">${esc(da.verification_uri || '验证页')}</a> 并确认，代码 <b class="mono">${esc(da.user_code || '')}</b> <span class="spin" id="devSpin"></span><span class="hint" id="devState">等待授权…</span></div>`;
      const maxTries = Math.ceil((da.expires_in || 600) / Math.max(2, da.interval || 5));
      let tries = 0;
      const poll = async () => {
        tries++;
        const sp = $('devSpin'); const stn = $('devState');
        if (tries > maxTries || !hint.isConnected) { if (stn) { stn.textContent = '已超时，请重新开始'; stn.className = 'hint'; } if (sp) sp.remove(); return; }
        try {
          const r = await api('/panel/api/login/device/poll', { method: 'POST', body: JSON.stringify({ deviceCode: da.device_code }) });
          if (r && r.ok) { toast('设备授权登录成功：' + (r.nickname || r.uid), 'ok'); closeOverlay(); await loadView(currentView); return; }
        } catch (e) {
          if (e.message && e.message !== 'unauthorized' && /过期|expired/i.test(e.message)) { if (stn) { stn.textContent = e.message; stn.className = 'hint'; } if (sp) sp.remove(); return; }
        }
        setTimeout(poll, Math.max(1500, (da.interval || 5) * 1000));
      };
      setTimeout(poll, Math.max(1500, (da.interval || 5) * 1000));
    } catch (e) { hint.textContent = e.message; toast(e.message, 'err'); }
  }
}

/* ── 视图：模型广场 ───────────────────────────────────── */
// 能力分类（后端归一化后的口径）。
const MOD_CATS = [
  ['chat', '对话'], ['image', '生图'], ['video', '视频'], ['asr', '语音识别'], ['tts', '语音合成'], ['embedding', '向量'],
];
function modCatLabel(c) {
  const hit = MOD_CATS.find(x => x[0] === c);
  return hit ? hit[1] : (c === 'vision' ? '图像理解' : c || '—');
}
function modCatOf(m) { return m.category || 'chat'; }
const MOD_LABEL = { text: '文本', image: '图像', video: '视频', audio: '音频' };
// 能力胶囊：分类 + 输入模态 + 输出模态 + 思考 + 倍率。
function modCaps(m) {
  const cat = modCatOf(m);
  const tags = [];
  const catCls = cat === 'chat' ? 'accent' : 'cyan';
  tags.push(`<span class="tag ${catCls}">${esc(modCatLabel(cat))}</span>`);
  if (m.variant_of) tags.push(`<span class="tag warn" title="变体（基于 ${esc(m.variant_of)}）">${/-highspeed$/i.test(m.id) ? '高速' : '变体'}</span>`);
  const ins = (m.input_modalities || []).filter(x => x !== 'text');
  const outs = (m.output_modalities || []).map(x => MOD_LABEL[x] || x);
  // 对话类：输入模态里带图像/视频才算多模态理解；生图/视频/语音类直接标生成方向。
  if (ins.length) tags.push(`<span class="tag">识${ins.map(x => MOD_LABEL[x] || x).join('·')}</span>`);
  if (cat !== 'chat' && outs.length) tags.push(`<span class="tag ok">${outs.join('·')}</span>`);
  if (cat === 'embedding') tags.push('<span class="tag">文本向量</span>');
  if (m.thinking && m.thinking !== 'disabled') tags.push('<span class="tag warn">思考</span>');
  if (m.credits && m.credits !== 'x1') tags.push(`<span class="tag">${esc(m.credits)}</span>`);
  if (m.available === false) tags.push(`<span class="tag bad" title="${esc(m.status_note || '上游未部署或暂不支持')}">不可用</span>`);
  return tags.join(' ');
}
function modCtx(m) {
  // 上下文：优先解析出的 token 数；解析不出时用上游原文（如 "254K"），否则 —。
  if (m.context_length > 0) return fmtNum(m.context_length);
  if (m.context_hint && /[0-9]/.test(m.context_hint)) return esc(m.context_hint);
  return '—';
}
function modPrice(m) {
  if (m.price_known === false) return '<span class="hint" title="价格目录未收录（新模型或变体），≈费用暂不估算">未定价</span>';
  const cat = modCatOf(m);
  if (cat !== 'chat') {
    if (m.output_price > 0) return (m.input_price > 0 ? `${esc(m.input_price)} / ` : '') + `${esc(m.output_price)}`;
    return '—';
  }
  if (m.input_price == null && m.output_price == null) return '—';
  return `${esc(m.input_price ?? 0)} / ${esc(m.output_price ?? 0)}${m.input_cached_price ? ' <span class="hint">缓存 ' + esc(m.input_cached_price) + '</span>' : ''}`;
}
function modelRows(st) {
  const kw = (st.q || '').trim().toLowerCase();
  return __models.filter(m => {
    if (st.fn && modCatOf(m) !== st.fn) return false;
    if (st.ctx && !ctxPass(m.context_length, st.ctx)) return false;
    if (st.mm && !modPass(m, st.mm)) return false;
    if (st.avail === 'available' && m.available === false) return false;
    if (st.avail === 'unavailable' && m.available !== false) return false;
    if (kw && ![m.id, m.name, m.upstream_key, m.provider, m.description, m.category].join(' ').toLowerCase().includes(kw)) return false;
    return true;
  });
}
// 上下文区间：v=0 表示未知，区间筛选时排除。
function ctxPass(v, ctx) {
  if (!ctx || ctx === 'all') return true;
  if (!v) return false;
  if (ctx === 'lt32k') return v < 32000;
  if (ctx === '32k-128k') return v >= 32000 && v < 128000;
  if (ctx === '128k-256k') return v >= 128000 && v < 256000;
  if (ctx === '256k-1m') return v >= 256000 && v < 1000000;
  if (ctx === 'ge1m') return v >= 1000000;
  return true;
}
// 输入模态筛选。
function modPass(m, mm) {
  if (!mm || mm === 'all') return true;
  const ins = (m.input_modalities || []);
  if (mm === 'text') return ins.length === 0 || (ins.length === 1 && ins[0] === 'text');
  if (mm === 'image') return ins.includes('image');
  if (mm === 'video') return ins.includes('video');
  return true;
}
const CTX_OPTS = [
  ['all', '全部上下文'], ['lt32k', '< 32K'], ['32k-128k', '32K–128K'],
  ['128k-256k', '128K–256K'], ['256k-1m', '256K–1M'], ['ge1m', '≥ 1M'],
];
const MM_OPTS = [['all', '全部模态'], ['text', '仅文本'], ['image', '含图像'], ['video', '含视频']];
async function viewModels(root) {
  const d = await api('/panel/api/models');
  const st = qs('models', { page: 1, size: 20, sort: 'context_length', dir: 'desc', q: '', fn: '', ctx: 'all', mm: 'all', avail: 'all' });
  const rows = d.models || [];
  __models = rows;
  const cats = Array.from(new Set(rows.map(modCatOf)));
  $('vmeta').textContent = rows.length + ' 个模型';
  const list = modelRows(st);
  const kw = (st.q || '').trim().toLowerCase();
  const cols = [
    { key: 'id', label: 'ID', sortable: true, mono: true, render: m => `<b>${hl(m.id, kw)}</b><div class="hint mono">${esc(m.upstream_key || '')}</div>` },
    { key: 'name', label: '名称', sortable: true, render: m => `<span title="${esc(m.description || '')}">${hl(m.name || '', kw)}</span>${m.provider ? `<div class="hint">${esc(m.provider)}</div>` : ''}` },
    { key: 'category', label: '能力', sortable: true, render: m => modCaps(m) },
    { key: 'account_support', label: '支持账号', sortable: true, right: true, mono: true, sortVal: m => (m.account_support == null ? -1 : m.account_support), render: m => (m.account_support == null ? '<span class="hint">—</span>' : esc(m.account_support)) },
    { key: 'context_length', label: '上下文', sortable: true, right: true, mono: true, sortVal: m => m.context_length || 0, render: modCtx },
    { key: 'max_output_tokens', label: '最大输出', sortable: true, right: true, mono: true, sortVal: m => m.max_output_tokens || 0, render: m => m.max_output_tokens > 0 ? fmtNum(m.max_output_tokens) : '—' },
    { key: 'input_price', label: '价格 入/出（元/M）', sortable: true, right: true, mono: true, sortVal: m => m.input_price || m.output_price || 0, render: modPrice },
  ];
  const fnOpts = [['', '全部能力']].concat(cats.map(f => [f, modCatLabel(f)]));
  const availOpts = [['all', '全部状态'], ['available', '可用'], ['unavailable', '不可用']];
  root.innerHTML = `
    <div class="box">
      <header><h3>${S().box}模型目录</h3><span class="grow"></span><span class="hint">数据来自上游模型目录 + 公开能力信息 + /v1/models，10 分钟自动刷新</span>
        <button class="btn sec sm" data-act="mod-probe" title="逐账号拉取 GET /v1/models（可用模型清单），更新模型能力矩阵与「支持账号」列">${S().refresh}实测账号模型</button></header>
      <div class="toolbar">
        <div class="search w-md">${S().search}<input type="text" data-mod-q placeholder="搜索 ID / 名称 / 厂商 / 描述" value="${esc(st.q || '')}"></div>
        ${sel('data-mod-fn', fnOpts, st.fn || '', 'w-sm')}
        ${sel('data-mod-ctx', CTX_OPTS, st.ctx || 'all', 'w-sm')}
        ${sel('data-mod-mm', MM_OPTS, st.mm || 'all', 'w-sm')}
        ${sel('data-mod-avail', availOpts, st.avail || 'all', 'w-sm')}
        <span class="grow"></span>
        <span class="hint">共 ${list.length} 个模型</span>
        <button class="btn ghost sm" data-act="mod-clear-filters">清空筛选</button>
      </div>
      <div id="modTable">${clientTable(list, cols, st, kw, { empty: '没有匹配的模型' })}</div>
    </div>`;
  const mt = $('modTable');
  mt._cols = cols; mt._rows = () => list;
  const q = root.querySelector('[data-mod-q]');
  if (q) q.addEventListener('input', () => { st.q = q.value; st.page = 1; filterModelTable(); });
  const fnSel = root.querySelector('[data-mod-fn]');
  if (fnSel) fnSel.addEventListener('change', () => { st.fn = fnSel.value; st.page = 1; filterModelTable(); });
  const ctxSel = root.querySelector('[data-mod-ctx]');
  if (ctxSel) ctxSel.addEventListener('change', () => { st.ctx = ctxSel.value; st.page = 1; filterModelTable(); });
  const mmSel = root.querySelector('[data-mod-mm]');
  if (mmSel) mmSel.addEventListener('change', () => { st.mm = mmSel.value; st.page = 1; filterModelTable(); });
  const avSel = root.querySelector('[data-mod-avail]');
  if (avSel) avSel.addEventListener('change', () => { st.avail = avSel.value; st.page = 1; filterModelTable(); });
}

/* ── 视图：用量统计 ───────────────────────────────────── */
async function viewUsage(root) {
  const st = qs('usage', { page: 1, size: 10, sort: 'total_tokens', dir: 'desc', hours: 72, tab: 'account', q: '' });
  const d = await api('/panel/api/usage?hours=' + encodeURIComponent(st.hours));
  const t = d.totals || {};
  const tab = st.tab;
  let rows = (tab === 'account' ? d.by_account || [] : d.by_model || []).slice();
  const kw = (st.q || '').trim().toLowerCase();
  if (kw) rows = rows.filter(x => (x.key + ' ' + (x.extra || '')).toLowerCase().includes(kw));
  const cols = tab === 'account' ? [
    { key: 'key', label: '账号', sortable: true, render: x => `<b>${hl(x.extra || x.key, kw)}</b><div class="hint mono">${hl(x.key, kw)}</div>` },
    { key: 'requests', label: '请求', sortable: true, right: true, mono: true },
    { key: 'errors', label: '错误', sortable: true, right: true, mono: true, render: x => x.errors ? `<span class="tag bad">${x.errors}</span>` : '0' },
    { key: 'prompt_tokens', label: 'Prompt', sortable: true, right: true, mono: true, render: x => fmtNum(x.prompt_tokens) },
    { key: 'completion_tokens', label: 'Completion', sortable: true, right: true, mono: true, render: x => fmtNum(x.completion_tokens) },
    { key: 'total_tokens', label: '合计', sortable: true, right: true, mono: true, render: x => fmtNum(x.total_tokens) },
    { key: 'avg_latency_ms', label: '平均延迟', sortable: true, right: true, mono: true, render: x => x.avg_latency_ms ? fmtSec(x.avg_latency_ms) : '—' },
    { key: 'life', label: '累计(全历史)', right: true, mono: true, render: x => x.life ? fmtNum(x.life.total_tokens) : '—' },
    { key: 'last_ok', label: '最近成功', sortable: true, sortVal: x => validTime(x.last_ok) || '', render: x => validTime(x.last_ok) ? esc(fmtTime(x.last_ok)) : '—' },
  ] : [
    { key: 'key', label: '模型', sortable: true, mono: true, render: x => `<b>${hl(x.key, kw)}</b>` },
    { key: 'requests', label: '请求', sortable: true, right: true, mono: true },
    { key: 'errors', label: '错误', sortable: true, right: true, mono: true, render: x => x.errors ? `<span class="tag bad">${x.errors}</span>` : '0' },
    { key: 'prompt_tokens', label: 'Prompt', sortable: true, right: true, mono: true, render: x => fmtNum(x.prompt_tokens) },
    { key: 'completion_tokens', label: 'Completion', sortable: true, right: true, mono: true, render: x => fmtNum(x.completion_tokens) },
    { key: 'total_tokens', label: '合计', sortable: true, right: true, mono: true, render: x => fmtNum(x.total_tokens) },
    { key: 'credits', label: '≈费用', sortable: true, right: true, mono: true, render: x => x.credits ? fmtMoney(x.credits) : '—' },
    { key: 'avg_tokens_per_second', label: '平均速度', sortable: true, right: true, mono: true, render: x => x.avg_tokens_per_second ? x.avg_tokens_per_second.toFixed(1) + ' t/s' : '—' },
  ];
  // 时序：按小时 / 按日
  const series = (d.series || []).filter(p => p.scope === (Number(st.hours) <= 48 ? 'hour' : 'day'));
  const pts = series.map(p => ({ t: p.t, v: p.requests || 0 }));
  const tokPts = series.map(p => ({ t: p.t, v: p.total_tokens || 0 }));
  // top 模型横向条
  const byModel = (d.by_model || []).slice(0, 8);
  const maxTok = Math.max(1, ...byModel.map(x => x.total_tokens || 0));
  const hoursOpts = [['24', '近 24 小时'], ['72', '近 3 天'], ['168', '近 7 天'], ['720', '近 30 天'], ['0', '全部历史']];
  root.innerHTML = `
    <div class="toolbar" style="border:none;padding:0 0 12px">
      ${sel('data-usg-hours', hoursOpts, String(st.hours), 'w-sm')}
      <span class="hint">本地台账${d.since ? '（自 ' + esc(d.since) + '）' : ''} · 文件 ${fmtNum(d.file_bytes || 0)} B</span>
    </div>
    <div class="stats">
      ${statCard('请求', fmtNum(t.requests || 0), '', '错误 ' + fmtNum(t.errors || 0), 'pulse')}
      ${statCard('Prompt Tokens', fmtNum(t.prompt_tokens || 0), '', '', 'chart')}
      ${statCard('Completion Tokens', fmtNum(t.completion_tokens || 0), '', '', 'chart')}
      ${statCard('合计 Tokens', fmtNum(t.total_tokens || 0), 'accent', '', 'chart')}
      ${statCard('平均延迟', t.avg_latency_ms ? fmtSec(t.avg_latency_ms) : '—', '', t.avg_tokens_per_second ? '吐字 ' + t.avg_tokens_per_second.toFixed(1) + ' t/s' : '', 'clock')}
      ${statCard('≈费用', t.credits ? fmtMoney(t.credits) : '—', '', '按模型目录价估算', 'money')}
    </div>
    <div class="grid-2">
      <div class="box"><header><h3>${S().chart}请求趋势</h3></header><div class="body">${barChart(pts, { height: 170, empty: '该时间窗内暂无数据' })}</div></div>
      <div class="box"><header><h3>${S().chart}模型 Token 占比 Top ${byModel.length}</h3></header><div class="body">${byModel.length ? `<div style="display:flex;flex-direction:column;gap:9px">${byModel.map(x => `<div><div class="row" style="justify-content:space-between;font-size:12px"><span class="mono">${esc(x.key)}</span><span class="mono hint">${fmtNum(x.total_tokens)}</span></div><div class="hbar"><i style="width:${Math.max(2, Math.round((x.total_tokens || 0) / maxTok * 100))}%"></i></div></div>`).join('')}</div>` : `<div class="empty">${S().empty}<span>暂无数据</span></div>`}</div></div>
    </div>
    <div class="box">
      <header><h3>${S().list}按维度明细</h3><span class="grow"></span>
        <div class="row" style="gap:4px"><button class="btn ${tab === 'account' ? '' : 'sec'} sm" data-usg-tab="account">按账号</button><button class="btn ${tab === 'model' ? '' : 'sec'} sm" data-usg-tab="model">按模型</button></div>
      </header>
      <div class="toolbar">
        <div class="search w-lg">${S().search}<input type="text" data-usg-q placeholder="搜索${tab === 'account' ? '账号 / 昵称' : '模型'}名称" value="${esc(st.q || '')}"></div>
        <span class="grow"></span>
        <button class="btn ghost sm" data-act="usg-clear-filters">清空筛选</button>
      </div>
      <div id="usgTable"></div>
    </div>`;
  const draw = () => {
    const kw2 = (st.q || '').trim().toLowerCase();
    let list = (tab === 'account' ? d.by_account || [] : d.by_model || []).slice();
    if (kw2) list = list.filter(x => (x.key + ' ' + (x.extra || '')).toLowerCase().includes(kw2));
    $('usgTable').innerHTML = clientTable(list, cols, st, kw2, { empty: '暂无用量记录（本地台账会在网关收到请求后记录）' });
  };
  root._usgDraw = draw;
  draw();
  const q = root.querySelector('[data-usg-q]');
  if (q) q.addEventListener('input', () => { st.q = q.value; st.page = 1; draw(); });
  root.querySelectorAll('[data-usg-tab]').forEach(b => b.addEventListener('click', () => { st.tab = b.dataset.usgTab; st.page = 1; reloadCurrent(); }));
  const h = root.querySelector('[data-usg-hours]');
  if (h) h.addEventListener('change', () => { st.hours = h.value; st.page = 1; reloadCurrent(); });
}

/* ── 视图：请求记录（后端分页排序筛选） ───────────────── */
const REQ_OUTCOME_OPTS = [['', '全部结果'], ['success', '成功'], ['http_error', 'HTTP 错误']];
const REQ_RETRY_OPTS = [['', '全部重试情况'], ['yes', '有换号重试'], ['no', '未重试']];
const REQ_CHANNEL_OPTS = [['', '全部通道'], ['sophnet', '标准 API'], ['sophteam', 'Team 桥']];
const REQ_RANGE_OPTS = [['all', '全部时间'], ['1h', '近 1 小时'], ['6h', '近 6 小时'], ['24h', '近 24 小时'], ['7d', '近 7 天'], ['custom', '自定义时间']];
// yyyy-MM-ddTHH:mm（datetime-local 与后端 parseTimeParam 通用）
function fmtDateTimeLocal(d) {
  const p = n => String(n).padStart(2, '0');
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + 'T' + p(d.getHours()) + ':' + p(d.getMinutes());
}
// 预设时间范围 → from（本地时间字符串）；all/custom 返回 ''。
function reqRangeFrom(range) {
  const map = { '1h': 1, '6h': 6, '24h': 24, '7d': 24 * 7 };
  if (!map[range]) return '';
  return fmtDateTimeLocal(new Date(Date.now() - map[range] * 3600 * 1000));
}
async function viewRequests(root) {
  const st = qs('requests', { page: 1, size: 20, sort: 'time', dir: 'desc', q: '', account: '', model: '', outcome: '', retried: '', channel: '', from: '', to: '', range: 'all' });
  if (!st.range) st.range = (st.from || st.to) ? 'custom' : 'all';
  if (st.range !== 'custom' && st.range !== 'all') st.from = reqRangeFrom(st.range);
  const custom = st.range === 'custom';
  const buildRange = () => custom
    ? `<span class="req-range"><input type="datetime-local" data-req="from" title="开始时间" value="${esc(st.from || '')}"><span class="hint">至</span><input type="datetime-local" data-req="to" title="结束时间" value="${esc(st.to || '')}"></span>`
    : '';
  root.innerHTML = `
      <div class="stats" id="reqStats"></div>
      <div class="box">
        <header><h3>${S().list}请求记录</h3><span class="grow"></span><span class="hint" id="reqMeta"></span></header>
        <div class="toolbar" id="reqToolbar">
          <div class="search w-md">${S().search}<input type="text" data-req="q" placeholder="搜索 request_id / 路径 / UA / IP" value="${esc(st.q || '')}"></div>
          <input class="w-md" type="text" data-req="account" placeholder="账号 uid（模糊）" value="${esc(st.account || '')}">
          <input class="w-md" type="text" data-req="model" placeholder="模型（模糊）" value="${esc(st.model || '')}">
          ${sel('data-req="outcome"', REQ_OUTCOME_OPTS, st.outcome || '')}
          ${sel('data-req="retried"', REQ_RETRY_OPTS, st.retried || '')}
          ${sel('data-req="channel"', REQ_CHANNEL_OPTS, st.channel || '')}
          ${sel('data-req-range', REQ_RANGE_OPTS, st.range || 'all', 'w-sm')}
          <span id="reqRangeSlot">${buildRange()}</span>
          <span class="grow"></span>
          <button class="btn ghost sm" data-act="req-clear">清空筛选</button>
        </div>
        <div id="reqTable"><div class="empty"><span class="spin"></span><span>正在加载请求记录…</span></div></div>
      </div>`;
  // 局部刷新：只更新统计/表头计数/表格，不重绘 toolbar（输入框保持焦点）
  const refresh = () => loadReqData(st);
  const bindReqRange = (scope) => {
    scope.querySelectorAll('[data-req="from"],[data-req="to"]').forEach(el => {
      el.addEventListener('change', () => { st[el.dataset.req] = el.value; st.page = 1; refresh(); });
    });
  };
  root._reqRefresh = refresh;
  {
    const tb = $('reqToolbar');
    const isText = k => k === 'q' || k === 'account' || k === 'model';
    tb.querySelectorAll('[data-req]').forEach(el => {
      const k = el.dataset.req;
      if (k === 'from' || k === 'to') return; // 由 bindReqRange 统一绑定
      if (isText(k)) {
        el.addEventListener('input', () => { st[k] = el.value; st.page = 1; debounce('req-filter', () => refresh(), 350); });
      } else {
        el.addEventListener('change', () => { st[k] = el.value; st.page = 1; refresh(); });
      }
    });
    const rangeSel = tb.querySelector('[data-req-range]');
    if (rangeSel) rangeSel.addEventListener('change', () => {
      st.range = rangeSel.value; st.page = 1;
      if (st.range === 'custom') { if (!st.from) st.from = reqRangeFrom('24h'); st.to = st.to || ''; }
      else { st.from = reqRangeFrom(st.range); st.to = ''; }
      // 自定义时间时显示起止输入；切换预设时隐藏
      const slot = $('reqRangeSlot');
      if (slot) slot.innerHTML = st.range === 'custom'
        ? `<span class="req-range"><input type="datetime-local" data-req="from" title="开始时间" value="${esc(st.from || '')}"><span class="hint">至</span><input type="datetime-local" data-req="to" title="结束时间" value="${esc(st.to || '')}"></span>`
        : '';
      if (slot) bindReqRange(slot);
      refresh();
    });
    bindReqRange(tb);
  }
  await refresh();
}

async function loadReqData(st) {
  if (!$('reqStats') || !$('reqTable')) return; // 视图已切走（延迟 debounce 触发）时丢弃
  const metaEl = $('reqMeta'); if (metaEl) metaEl.textContent = '加载中…';
  const params = new URLSearchParams();
  params.set('limit', st.size); params.set('page', st.page); params.set('sort', st.sort); params.set('order', st.dir);
  ['q', 'account', 'model', 'outcome', 'retried', 'channel', 'from', 'to'].forEach(k => { if (st[k]) params.set(k, st[k]); });
  const d = await api('/panel/api/request_logs?' + params.toString());
  const es = d.entries || [];
  const m = d.metrics || {};
  $('reqStats').innerHTML = statCard('进程内请求', fmtNum(m.completed || 0), '', '成功 ' + fmtNum(m.succeeded || 0) + ' · 失败 ' + fmtNum(m.failed || 0) + '（自进程启动）', 'pulse') +
    statCard('成功率', m.success_rate != null && m.completed ? Math.round(m.success_rate) + '%' : '—', m.success_rate >= 95 ? 'ok' : (m.completed && m.success_rate < 80 ? 'bad' : ''), 'HTTP ' + (m.http_success_rate != null && m.completed ? Math.round(m.http_success_rate) + '%' : '—'), 'check') +
    statCard('平均耗时', m.avg_duration_ms ? fmtSec(m.avg_duration_ms) : '—', '', '', 'clock') +
    statCard('在途', fmtNum(m.in_flight || 0), '', '', 'refresh') +
    statCard('归档', (m.archive && m.archive.enabled) ? fmtNum(m.archive.files || 0) + ' 文件' : '关闭', '', (m.archive && m.archive.enabled) ? fmtNum(m.archive.bytes || 0) + ' B' : '仅内存', 'box');
  $('reqMeta').textContent = '共 ' + fmtNum(d.total != null ? d.total : es.length) + ' 条' + (d.archived ? '（归档 ' + d.limit + ' / 页）' : '（内存最近事件）');
  const ecols = [
    { key: 'time', label: '时间', sortable: true, render: e => `<span class="mono nowrap">${esc(fmtTimeSec(e.time))}</span>` },
    { key: 'path', label: '路径', sortable: true, mono: true, render: e => `<span class="nowrap">${esc(e.path || '—')}</span>` },
    { key: 'channel', label: '通道', sortable: true, render: e => e.channel === 'sophteam' ? '<span class="tag accent" title="Sophteam Team 桥（消耗仅 SophTeam 可用额度）">Team</span>' : '<span class="tag" title="标准 SophNet API">API</span>' },
    { key: 'model', label: '模型', sortable: true, mono: true, render: e => `<span class="nowrap">${hl(e.model || '—', st.model || st.q)}</span>` },
    { key: 'account', label: '账号', sortable: true, hint: true, render: e => `<span class="nowrap">${hl(e.account || '—', st.account || st.q)}</span>` },
    { key: 'status', label: '状态码', sortable: true, right: true, mono: true, render: e => `<span class="tag ${e.ok ? 'ok' : 'bad'}">${e.status || '—'}</span>` },
    { key: 'outcome', label: '结果', render: e => `<span class="tag ${e.ok ? 'ok' : 'warn'}">${esc(e.outcome || '—')}</span>` },
    { key: 'attempts', label: '尝试', sortable: true, right: true, mono: true, render: e => e.attempts > 1 ? `<span class="tag warn" title="换号重试 ${e.attempts - 1} 次">${e.attempts} 次</span>` : (e.attempts ? `${e.attempts}` : '—') },
    { key: 'duration', label: '耗时', sortable: true, right: true, mono: true, render: e => e.duration_ms != null ? `<span class="nowrap">${fmtSec(e.duration_ms)}</span>` : '—' },
    { key: 'ttfb', label: 'TTFB', sortable: true, right: true, mono: true, render: e => e.ttfb_ms ? `<span class="nowrap">${fmtSec(e.ttfb_ms)}</span>` : '—' },
    { key: 'total_tokens', label: 'Tokens 入/出', sortable: true, right: true, mono: true, render: e => e.prompt_tokens != null ? `<span class="nowrap">${fmtNum(e.prompt_tokens)} / ${fmtNum(e.completion_tokens || 0)}</span>` : '—' },
    { key: 'ops', label: '', right: true, render: e => (e.total_tokens || e.attempts || e.has_credit || e.cache_hit_tokens || e.tool_calls || e.client_ip) ? `<button class="btn ghost sm" data-act="req-detail" data-exp="${esc(e.time + '|' + (e.request_id || ''))}">详情</button>` : '' },
  ];
  const pager = `<div class="pager"><span>共 <b class="mono">${d.total != null ? d.total : es.length}</b> 条 · 第 ${d.page} / ${Math.max(1, d.pages)} 页</span><span class="grow"></span><select data-tpsize>${PAGE_SIZES.map(s => `<option value="${s}" ${s === st.size ? 'selected' : ''}>${s} 条/页</option>`).join('')}</select>
    <button data-tpage="${st.page - 1}" ${d.page <= 1 ? 'disabled' : ''}>‹</button><button data-tpage="${st.page + 1}" ${d.page >= d.pages ? 'disabled' : ''}>›</button></div>`;
  window.__reqMap = {};
  es.forEach(e => { window.__reqMap[e.time + '|' + (e.request_id || '')] = e; });
  $('reqTable').innerHTML = es.length ? `<div class="tbl-wrap"><table><thead><tr>${ecols.map(c => c.sortable ? `<th class="sortable ${st.sort === c.key ? 'on ' + st.dir : ''} ${c.right ? 'right' : ''}" data-rqsort="${c.key}">${esc(c.label)}<span class="arr">▲</span></th>` : `<th class="${c.right ? 'right' : ''}">${esc(c.label)}</th>`).join('')}</tr></thead><tbody>${es.map(e => `<tr>${ecols.map(c => `<td class="${c.mono ? 'mono' : ''} ${c.right ? 'right' : ''}">${c.render ? c.render(e) : (e[c.key] || '—')}</td>`).join('')}</tr>`).join('')}</tbody></table></div>${pager}` : `<div class="empty">${S().empty}<span>暂无请求记录${Object.values(st).some(v => v && typeof v === 'string') ? '（匹配当前筛选）' : ''}</span></div>${pager}`;
}
function showReqDetail(key) {
  const e = window.__reqMap && window.__reqMap[key];
  if (!e) return;
  const trail = Array.isArray(e.trail) ? e.trail : [];
  const trailRows = trail.map((a, i) => {
    const parts = [];
    if (a.account) parts.push(a.account);
    if (a.status) parts.push('HTTP ' + a.status);
    if (a.kind) parts.push(a.kind);
    if (a.ms) parts.push(a.ms + 'ms');
    let line = parts.join(' · ');
    if (a.msg) line += (line ? ' — ' : '') + a.msg;
    return ['尝试 ' + (i + 1), line || '—'];
  });
  const rows = [
    ['请求 ID', e.request_id], ['时间', fmtTimeSec(e.time)], ['路径', e.path],
    ['通道', e.channel === 'sophteam' ? 'Team 桥（sophteam）' : '标准 API（sophnet）'],
    ['账号', e.account], ['模型', e.model], ['HTTP 状态', e.status], ['结果', e.outcome],
    ['总耗时', e.duration_ms != null ? fmtSec(e.duration_ms) : ''], ['TTFB', e.ttfb_ms ? fmtSec(e.ttfb_ms) : ''],
    ['上游 TTFB', e.upstream_ttfb_ms ? fmtSec(e.upstream_ttfb_ms) : ''],
    ['尝试次数', e.attempts ? e.attempts + (e.attempts > 1 ? '（换号重试 ' + (e.attempts - 1) + ' 次）' : '') : ''],
    ...trailRows,
    ['Prompt Tokens', e.prompt_tokens], ['Completion Tokens', e.completion_tokens], ['Total Tokens', e.total_tokens],
    ['缓存命中', e.cache_hit_tokens], ['缓存未命中', e.cache_miss_tokens],
    ['费用', e.has_credit || e.credit ? fmtMoney(e.credit) : '—'],
    ['工具声明 / 调用', (e.tools_declared || 0) + ' / ' + (e.tool_calls || 0)],
    ['客户端 IP', e.client_ip], ['User-Agent', e.user_agent],
  ].filter(r => r[1] !== undefined && r[1] !== null && r[1] !== '');
  openDrawer('请求详情', `<div class="kv">${rows.map(r => `<div class="k">${esc(r[0])}</div><div class="v mono">${esc(r[1])}</div>`).join('')}</div>`);
}

/* ── 视图：月度账单 ───────────────────────────────────── */
/* 月度账单页：全账号账单聚合很慢（200+ 账号 × 上游 ~0.15s，服务端并发 8 也要约 4 秒）。
   所以页面先立刻渲染骨架，优先用浏览器本地缓存（localStorage，按区间存）秒开；
   只有没有缓存时才等待接口；要拿最新数据点「刷新」按钮（强制跳过服务端缓存）。 */
const BILL_CACHE_KEY = 's2a_billing_cache_v1';
function billCacheAll() {
  try { const o = JSON.parse(localStorage.getItem(BILL_CACHE_KEY) || '{}'); return (o && typeof o === 'object' && !Array.isArray(o)) ? o : {}; } catch (e) { return {}; }
}
function billCacheGet(begin, end) {
  const c = billCacheAll()[begin + '|' + end];
  return (c && Array.isArray(c.rows)) ? c : null;
}
function billCachePut(begin, end, entry) {
  try {
    const all = billCacheAll();
    all[begin + '|' + end] = entry;
    const keys = Object.keys(all).sort((a, b) => (all[a].savedAt || 0) - (all[b].savedAt || 0));
    while (keys.length > 8) delete all[keys.shift()];   // 只保留最近 8 个区间
    localStorage.setItem(BILL_CACHE_KEY, JSON.stringify(all));
  } catch (e) { /* 隐私模式 / 配额满：忽略，内存仍可用 */ }
}
function billStatsHTML(s, begin, end) {
  if (!s) return `
    ${statCard('区间费用合计', '—', '', begin + ' ~ ' + end, 'money')}
    ${statCard('预测月末合计', '—', '', '', 'chart')}
    ${statCard('区间 Tokens 合计', '—', '', '', 'pulse')}
    ${statCard('项目数合计', '—', '', '', 'layers')}`;
  return `
    ${statCard('区间费用合计', fmtMoney(s.cost || 0), 'accent', begin + ' ~ ' + end, 'money')}
    ${statCard('预测月末合计', fmtMoney(s.estimate || 0), '', (s.accounts || 0) + ' 个账号', 'chart')}
    ${statCard('区间 Tokens 合计', fmtNum(s.tokens || 0), '', '', 'pulse')}
    ${statCard('项目数合计', s.projects || 0, '', '', 'layers')}`;
}
async function viewBilling(root) {
  const st = qs('billing', { begin: '', end: '', q: '', page: 1, size: 20, sort: 'cost', dir: 'desc' });
  const now = new Date();
  const ymEnd = now.getFullYear() + '-' + String(now.getMonth() + 1).padStart(2, '0') + '-' + String(now.getDate()).padStart(2, '0');
  if (!st.begin) st.begin = ymEnd.slice(0, 8) + '01';
  if (!st.end) st.end = ymEnd;

  let rows = [];
  const makeCols = kw => [
    { key: 'uid', label: '账号', sortable: true, sortVal: r => (r.name || '') + r.uid, render: r => `<div><b>${hl(r.name || r.uid, kw)}</b></div>${r.name ? `<div class="hint mono">UID ${hl(r.uid, kw)}</div>` : ''}` },
    { key: 'cost', label: '区间费用（¥）', sortable: true, right: true, mono: true, sortVal: r => r.error ? -1 : (r.cost || 0), render: r => r.error ? `<span class="tag bad" title="${esc(r.error)}">失败</span>` : `<b>${fmtMoney(r.cost)}</b>` },
    { key: 'estimate', label: '预测月末（¥）', sortable: true, right: true, mono: true, sortVal: r => r.error ? -1 : (r.estimate || 0), render: r => r.error ? '—' : fmtMoney(r.estimate) },
    { key: 'tokens', label: 'Tokens', sortable: true, right: true, mono: true, sortVal: r => r.error ? -1 : (r.tokens || 0), render: r => r.error ? '—' : fmtNum(r.tokens) },
    { key: 'projects', label: '项目数', sortable: true, right: true, mono: true, sortVal: r => r.error ? -1 : (r.projects || 0), render: r => r.error ? '—' : (r.projects || 0) },
    { key: 'ops', label: '', right: true, render: r => `<button class="btn sec sm" data-act="bill-open" data-uid="${esc(r.uid)}">详情</button>` },
  ];
  const drawTable = () => {
    const tb = $('billTable'); if (!tb) return;
    const kw = (st.q || '').trim().toLowerCase();
    const list = rows.filter(r => !kw || [r.uid, r.name].join(' ').toLowerCase().includes(kw));
    tb.innerHTML = clientTable(list, makeCols(kw), st, kw, { empty: rows.length ? '无匹配账号' : '该区间无账单数据', rowClick: true, rowKey: 'uid' });
    root._billDraw = drawTable;
  };
  const applyEntry = (entry, source) => {
    rows = entry.rows || [];
    $('billStats').innerHTML = billStatsHTML(entry.summary || {}, entry.begin || st.begin, entry.end || st.end);
    drawTable();
    const meta = $('billMeta');
    if (meta) {
      if (source === 'local') {
        meta.innerHTML = `<span title="浏览器本地缓存；点「刷新」重新拉取全部账号账单">本地缓存 · ${esc(fmtTimeShort(entry.savedAt ? new Date(entry.savedAt).toISOString() : entry.at))}</span>`;
      } else if (source === 'server-cached') {
        meta.textContent = '缓存 ' + fmtTime(entry.at).slice(11, 16);
      } else {
        meta.textContent = '更新于 ' + fmtTime(entry.at).slice(11, 16);
      }
    }
  };
  const fetchBilling = async force => {
    const q = '?begin=' + encodeURIComponent(st.begin) + '&end=' + encodeURIComponent(st.end) + (force ? '&refresh=1' : '');
    const [d, ov] = await Promise.all([
      api('/panel/api/billing' + q),
      api('/panel/api/overview').catch(() => null),
    ]);
    if (ov) lastOverview = ov;
    const accInfo = {}; ((ov && ov.accounts) || []).forEach(a => { accInfo[a.uid] = a; });
    const rs = (d.accounts || []).map(r => {
      const o = accInfo[r.uid];
      const rn = r.nickname || '';
      const name = (o && o.nickname && o.nickname !== r.uid) ? o.nickname : (rn && rn !== r.uid ? rn : '');
      return { uid: r.uid, name, cost: r.cost, estimate: r.estimate, tokens: r.tokens, projects: r.projects, error: r.error || '' };
    });
    return { begin: d.begin || st.begin, end: d.end || st.end, at: d.cached_at || new Date().toISOString(), cached: !!d.cached, summary: d.summary || {}, rows: rs, savedAt: Date.now() };
  };

  root.innerHTML = `
    <div id="billStats">${billStatsHTML(null, st.begin, st.end)}</div>
    <div class="box">
      <header><h3>${S().bill}账号账单</h3><span class="grow"></span>
        <span class="hint" id="billMeta"></span>
        <button class="btn sec sm" id="billReloadBtn" data-act="bill-reload" title="重新向上游拉取全部账号账单（跳过服务端 5 分钟缓存）">${S().refresh}刷新</button>
      </header>
      <div class="toolbar">
        <div class="search w-lg">${S().search}<input type="text" data-bill-q placeholder="搜索账号 UID / 昵称" value="${esc(st.q || '')}"></div>
        <span class="req-range"><input type="date" id="billBegin" value="${esc(st.begin)}"><span class="hint">至</span><input type="date" id="billEnd" value="${esc(st.end)}"></span>
        <span class="grow"></span>
        <button class="btn ghost sm" data-act="bill-clear-filters">清空筛选</button>
      </div>
      <div id="billTable"><div class="empty"><span class="spin"></span><span>正在拉取全部账号账单…</span></div></div>
    </div>`;
  root._billDraw = drawTable;
  const bq = root.querySelector('[data-bill-q]');
  if (bq) bq.addEventListener('input', () => { st.q = bq.value; st.page = 1; if (root._billDraw) root._billDraw(); });
  $('billBegin').addEventListener('change', () => { st.begin = $('billBegin').value; st.page = 1; reloadCurrent(); });
  $('billEnd').addEventListener('change', () => { st.end = $('billEnd').value; st.page = 1; reloadCurrent(); });

  const gen = (root._billGen = (root._billGen || 0) + 1);
  const loadData = async force => {
    const btn = $('billReloadBtn');
    const meta = $('billMeta');
    if (force && btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span>刷新中…'; }
    if (force && meta) meta.textContent = '正在向上游拉取全部账号账单…';
    try {
      const entry = await fetchBilling(force);
      if (currentView !== 'billing' || root._billGen !== gen) return;
      billCachePut(st.begin, st.end, entry);
      applyEntry(entry, entry.cached && !force ? 'server-cached' : 'fresh');
      if (force) toast('账单已刷新', 'ok');
    } catch (e) {
      if (currentView !== 'billing' || root._billGen !== gen) return;
      if (force) {
        toast('刷新失败：' + (e.message || e), 'err');
        if (meta) meta.textContent = '';
      } else if ($('billTable')) {
        $('billTable').innerHTML = `<div class="notice warn">${S().alert}<div>加载账单失败：${esc(e.message || String(e))}</div></div>`;
        if (meta) meta.textContent = '';
      }
    } finally {
      if (currentView === 'billing' && root._billGen === gen && btn) { btn.disabled = false; btn.innerHTML = S().refresh + '刷新'; }
      root._billBusy = false;
    }
  };
  root._billRefresh = async () => {
    if (root._billBusy) return;
    root._billBusy = true;
    await loadData(true);
  };

  // 本地缓存优先：秒开；没有缓存才等接口。刷新一律手动点「刷新」。
  const cached = billCacheGet(st.begin, st.end);
  if (cached) applyEntry(cached, 'local');
  else { root._billBusy = true; await loadData(false); }
}

// 单账号账单详情弹窗（按日趋势 + 近 12 月趋势 + 按项目 + 按日明细）。
async function openBillDetail(uid) {
  // 详情弹窗用独立状态：与主页面 QS.billing 共用时，弹窗的 size/sort/page/q
  // 会覆盖主表分页排序（点开弹窗后主表变乱）。弹窗只需 begin/end 区间来自主表。
  const main = qs('billing', { begin: '', end: '', q: '', page: 1, size: 20, sort: 'cost', dir: 'desc', force: false });
  const st = window.__billDetailSt || (window.__billDetailSt = { q: '', page: 1, size: 10, sort: 'date', dir: 'desc' });
  st.begin = main.begin; st.end = main.end;
  const a = ((lastOverview && lastOverview.accounts) || []).find(x => x.uid === uid) || {};
  const nm = a.nickname && a.nickname !== uid ? a.nickname : uid;
  openModalWide('账单详情 · ' + nm, `<div id="billDetailBody"><div class="empty"><span class="spin"></span><span>正在加载…</span></div></div>`, null, 'bill-modal');
  const box = $('billDetailBody');
  try {
    const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/billing?begin=' + encodeURIComponent(st.begin) + '&end=' + encodeURIComponent(st.end));
    const b = d.billing || {};
    const dates = b.dates || [];
    const cost = (b.totalCost || []).map((v, i) => ({ t: dates[i] || String(i), v: v || 0 }));
    const tok = (b.totalToken || []).map((v, i) => ({ t: dates[i] || String(i), v: v || 0 }));
    const projs = d.projects || [];
    let bm = null;
    try { bm = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/billing_month'); } catch (e) {}
    const monthPts = bm ? (bm.months || []).map((mo, i) => ({ t: mo, v: (bm.total_cost || [])[i] || 0 })) : [];
    const days = dates.map((dt, i) => ({ date: dt, cost: (b.totalCost || [])[i] || 0, tokens: (b.totalToken || [])[i] || 0 }));
    const k = (st.q || '').trim().toLowerCase();
    const dayCols = [
      { key: 'date', label: '日期', sortable: true, mono: true },
      { key: 'cost', label: '费用（¥）', sortable: true, right: true, mono: true, render: x => fmtMoney(x.cost) },
      { key: 'tokens', label: 'Tokens', sortable: true, right: true, mono: true, render: x => fmtNum(x.tokens) },
    ];
    const maxP = Math.max(1, ...projs.map(x => x.total_cost || 0));
    box.innerHTML = `
      <div class="stats" style="margin-bottom:14px">
        ${statCard('区间费用', fmtMoney(b.currentMonthFee), 'accent', b.currentMonthDaysRange || (d.begin + ' ~ ' + d.end), 'money')}
        ${statCard('预测月末', fmtMoney(b.estimateMonthFee), '', '', 'chart')}
        ${statCard('累计 Token', fmtNum(tok.reduce((s2, p) => s2 + p.v, 0)), '', '', 'pulse')}
        ${statCard('项目数', projs.length, '', '', 'layers')}
      </div>
      <div class="grid-2" style="margin-bottom:14px">
        <div class="acc-card" style="margin:0"><div class="t">每日费用（¥）</div>${barChart(cost, { height: 150, empty: '该区间无费用数据' })}</div>
        <div class="acc-card" style="margin:0"><div class="t">每日 Tokens</div>${barChart(tok, { height: 150, empty: '该区间无 Token 数据' })}</div>
      </div>
      ${monthPts.length ? `<div class="acc-card" style="margin-bottom:14px"><div class="t">${S().chart}近 12 个月费用趋势</div>${lineChart(monthPts, { height: 150, empty: '暂无月度数据' })}</div>` : ''}
      <div class="acc-card" style="margin-bottom:14px"><div class="t">${S().layers}按项目汇总</div><div class="tbl-wrap">${projs.length ? `<table><thead><tr><th>项目</th><th class="right">费用（¥）</th><th class="right">Tokens</th><th style="width:30%">占比</th></tr></thead><tbody>${projs.slice().sort((x, y) => (y.total_cost || 0) - (x.total_cost || 0)).map(p => `<tr><td><b>${esc(p.name)}</b><div class="hint mono">${esc(p.project_id)}</div></td><td class="mono right">${fmtMoney(p.total_cost)}</td><td class="mono right">${fmtNum(p.total_tokens)}</td><td><div class="hbar"><i style="width:${Math.max(2, Math.round((p.total_cost || 0) / maxP * 100))}%"></i></div></td></tr>`).join('')}</tbody></table>` : `<div class="empty">${S().empty}<span>无项目数据</span></div>`}</div></div>
      <div class="acc-card" style="margin-bottom:0"><div class="t">${S().clock}按日明细<span class="grow"></span><div class="search w-md">${S().search}<input type="text" data-bill-q placeholder="筛选日期，如 2026-12" value="${esc(st.q || '')}"></div></div><div id="billDays">${clientTable(days.filter(x => !k || x.date.includes(k)), dayCols, st, k, { empty: '无日明细' })}</div></div>`;
    const bq = box.querySelector('[data-bill-q]');
    if (bq) bq.addEventListener('input', () => { st.q = bq.value; st.page = 1; const k2 = st.q.trim().toLowerCase(); $('billDays').innerHTML = clientTable(days.filter(x => !k2 || x.date.includes(k2)), dayCols, st, k2, { empty: '无日明细' }); });
  } catch (e) {
    box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`;
  }
}

/* ── 视图：余额看板 ───────────────────────────────────── */
// 全账号 dashboard 聚合慢（200+ 账号 × 上游 billing_board，服务端并发 16 仍要几秒）：
// 进页面立即渲染骨架，优先浏览器本地缓存（localStorage）秒开；要最新数据点「刷新」。
let __balData = null; // 内存缓存（同会话内切页不重复请求）
const BAL_CACHE_KEY = 's2a_balance_cache_v1';
function balCacheLoad() {
  try { const o = JSON.parse(localStorage.getItem(BAL_CACHE_KEY) || 'null'); return (o && Array.isArray(o.rows)) ? o : null; } catch (e) { return null; }
}
function balCacheSave(entry) { try { localStorage.setItem(BAL_CACHE_KEY, JSON.stringify(entry)); } catch (e) { /* 配额满/隐私模式忽略 */ } }
async function viewBalance(root) {
  const st = qs('balance', { page: 1, size: 20, sort: 'currentBalance', dir: 'desc', q: '', bal: 'all', scope: 'all' });
  let rows = [], dashRows = [], names = {}, __balMeta = null;
  const rowName = uid => { const nm = names[uid]; return (nm && nm !== uid) ? nm : uid; };
  const num = (r, k) => r && r.balance ? +r.balance[k] || 0 : 0;
  // 余额看板行的统一筛选（关键词 + 状态 + 信控范围），统计卡与列表共用同一结果。
  const filterRows = () => {
    const kw = (st.q || '').trim().toLowerCase();
    return rows.filter(r => {
      const b = r.balance;
      if (st.bal === 'alert' && !isBalanceAlert(b)) return false;
      if (st.bal === 'nobal' && b) return false;
      if (st.bal === 'zero' && !(b && usableBalance(b) <= 0)) return false;
      if (st.bal === 'team' && !(b && teamQuota(b) > 0)) return false;
      if (st.bal === 'debt' && !(b && (+b.currentDebt || 0) > 0)) return false;
      if (st.bal === 'ok' && !(b && usableBalance(b) > 0)) return false;
      if (st.scope && st.scope !== 'all') {
        if (!b) return false; // 未刷新余额的账号不参与信控范围筛选
        const sc = String(b.creditLimitScope || '').toUpperCase();
        if (st.scope === 'all_scope') { if (sc !== 'ALL') return false; }
        else if (st.scope === 'team_scope') { if (!(sc === 'SOPHTEAM' || sc === 'SOPHTEAM_CODE' || b.creditLimitLocked)) return false; }
        else if (st.scope === 'none') { if ((+b.creditLimit || 0) > 0) return false; }
      }
      if (kw && ![r.uid, rowName(r.uid), b && b.creditLimitScope, b && creditScopeLabel(b.creditLimitScope)].join(' ').toLowerCase().includes(kw)) return false;
      return true;
    }).sort((x, y) => {
      // 默认（currentBalance 降序）时：未刷新余额 / 无可用余额的账号沉底更直观
      return 0;
    });
  };
  const drawTable = () => {
    const tb = $('balTable'); if (!tb) return;
    const kw = (st.q || '').trim().toLowerCase();
    const cols = [
      { key: 'uid', label: '账号', sortable: true, sortVal: r => rowName(r.uid) + r.uid, render: r => { const nm = rowName(r.uid); return `<div><b>${hl(nm, kw)}</b></div>${nm !== r.uid ? `<div class="hint mono">UID ${hl(r.uid, kw)}</div>` : ''}`; } },
      { key: 'currentBalance', label: 'API 可用余额', sortable: true, right: true, mono: true, sortVal: r => r.balance ? (usableBalance(r.balance) ?? -Infinity) : -Infinity, render: r => r.balance ? balCellHTML(r.balance, isBalanceAlert(r.balance)) : '—' },
      { key: 'team', label: 'Team 额度', sortable: true, right: true, mono: true, sortVal: r => r.balance ? teamQuota(r.balance) : -Infinity, render: r => r.balance ? teamQuotaCell(r) : '—' },
      { key: 'currentBalanceWithoutGift', label: '充值', sortable: true, right: true, mono: true, sortVal: r => num(r, 'currentBalanceWithoutGift'), render: r => r.balance ? moneyCell(r.balance.currentBalanceWithoutGift, '充值余额（不含赠送）') : '—' },
      { key: 'currentGiftBalance', label: '赠送', sortable: true, right: true, mono: true, sortVal: r => num(r, 'currentGiftBalance'), render: r => r.balance ? moneyCell(r.balance.currentGiftBalance, '赠送余额') : '—' },
      { key: 'creditLimit', label: '信控', sortable: true, right: true, mono: true, sortVal: r => num(r, 'creditLimit'), render: r => {
        const b = r.balance;
        if (!b) return '—';
        const c = +b.creditLimit || 0;
        if (!c) return '—';
        const rem = Math.max(0, c - (+b.currentDebt || 0));
        if (creditUsableForAPI(b)) return `<span title="信控 ${fmtMoney(c)} · 剩余 ${fmtMoney(rem)} · 可用于 API">${fmtMoney(c)} <span class="tag ok">API 可用</span></span>`;
        const why = b.creditLimitLocked ? '已锁定' : '仅 ' + creditScopeLabel(b.creditLimitScope) + ' 可用';
        return `<span title="信控 ${fmtMoney(c)} · 剩余 ${fmtMoney(rem)} · ${esc(why)}">${fmtMoney(c)} <span class="tag warn">${esc(why)}</span></span>`;
      } },
      { key: 'creditRemain', label: '信控剩余', sortable: true, right: true, mono: true, sortVal: r => r.balance ? Math.max(0, (+r.balance.creditLimit || 0) - (+r.balance.currentDebt || 0)) : -Infinity, render: r => {
        const b = r.balance;
        if (!b) return '<span class="dim">—</span>';
        const c = +b.creditLimit || 0;
        if (!c) return '<span class="dim">—</span>';
        const rem = Math.max(0, c - (+b.currentDebt || 0));
        const scope = creditScopeLabel(b.creditLimitScope);
        const why = b.creditLimitLocked ? '信控已锁定' : (creditUsableForAPI(b) ? 'API 可用' : '仅 ' + scope + ' 可用');
        return `<span title="信控 ${fmtMoney(c)} − 欠费 ${fmtMoney(b.currentDebt)} = 剩余 ${fmtMoney(rem)} · ${esc(why)}">${fmtMoney(rem)}</span>`;
      } },
      { key: 'currentDebt', label: '欠费', sortable: true, right: true, mono: true, sortVal: r => num(r, 'currentDebt'), render: r => (r.balance && r.balance.currentDebt) ? `<span class="tag bad">${fmtMoney(r.balance.currentDebt)}</span>` : '—' },
      { key: 'alert', label: '提醒', sortable: true, sortVal: r => isBalanceAlert(r.balance) ? 1 : 0, render: r => {
        if (!r.balance) return '<span class="hint" title="尚未刷新过余额">未刷新</span>';
        return isBalanceAlert(r.balance) ? '<span class="tag warn"><span class="p"></span>预警</span>' : '<span class="hint">正常</span>';
      } },
      { key: 'ops', label: '', right: true, render: r => `<button class="btn sec sm" data-act="bal-open" data-uid="${esc(r.uid)}">详情</button>` },
    ];
    const list = filterRows();
    const cntEl = $('balCount');
    if (cntEl) cntEl.textContent = `共 ${list.length} / ${rows.length} 个`;
    tb.innerHTML = clientTable(list, cols, st, kw, { empty: rows.length ? '无匹配账号' : '暂无余额数据，点击「刷新」拉取', rowClick: true, rowKey: 'uid' });
    root._balFilter = drawTable;
  };
  const applyData = (rowsIn, dashIn, namesIn, meta) => {
    rows = rowsIn || []; dashRows = dashIn || []; names = namesIn || {}; __balMeta = meta || null;
    const dashMap = {}; dashRows.forEach(r => { dashMap[r.uid] = r; });
    // 统计卡与列表使用同一筛选结果（筛选后合计随之变化），避免「筛选了却还是全量数字」的错位。
    const fr = filterRows();
    const tot = fr.reduce((s, r) => s + (r.balance ? usableBalance(r.balance) || 0 : 0), 0);
    const recharge = fr.reduce((s, r) => s + num(r, 'currentBalanceWithoutGift'), 0);
    const gift = fr.reduce((s, r) => s + num(r, 'currentGiftBalance'), 0);
    const credit = fr.reduce((s, r) => s + num(r, 'creditLimit'), 0);
    const restricted = fr.reduce((s, r) => s + (r.balance && !creditUsableForAPI(r.balance) ? (+r.balance.creditLimit || 0) : 0), 0);
    const sophteamOnly = fr.reduce((s, r) => s + num(r, 'sophteamOnlyBalance'), 0);
    const teamTotal = fr.reduce((s, r) => s + (r.balance ? teamQuota(r.balance) : 0), 0);
    const debt = fr.reduce((s, r) => s + num(r, 'currentDebt'), 0);
    const monthFee = fr.reduce((s, r) => s + ((dashMap[r.uid] && dashMap[r.uid].dashboard && dashMap[r.uid].dashboard.curMonthFee) || 0), 0);
    const todayFee = fr.reduce((s, r) => s + ((dashMap[r.uid] && dashMap[r.uid].dashboard && dashMap[r.uid].dashboard.todayFee) || 0), 0);
    const alertCnt = fr.filter(r => isBalanceAlert(r.balance)).length;
    const nobalCnt = fr.filter(r => !r.balance).length;
    const filtered = fr.length !== rows.length;
    const extraSub = (restricted > 0 ? `，另有仅 SophTeam 可用的信控 ${fmtMoney(restricted)} 未计入` : '') + (sophteamOnly > 0 ? `；SophTeam 专用余额 ${fmtMoney(sophteamOnly)} 未计入` : '');
    const scopeSub = filtered ? `已筛选 ${fr.length} / ${rows.length} 个账号` : `${rows.length} 个账号${nobalCnt ? '（' + nobalCnt + ' 个未刷新）' : ''}`;
    $('balStats').innerHTML = `
        ${statCard('账号总可用余额', fmtMoney(tot), 'accent', scopeSub + ' · API 可用' + extraSub, 'money')}
        ${statCard('充值余额合计', fmtMoney(recharge), '', '', 'chart')}
        ${statCard('赠送余额合计', fmtMoney(gift), '', '', 'gift')}
        ${statCard('本月费用合计', fmtMoney(monthFee), '', '今日 ' + fmtMoney(todayFee), 'bill')}
        ${statCard('Team 额度合计', fmtMoney(teamTotal), teamTotal > 0 ? 'accent' : '', 'Team 桥可用' + (teamTotal > 0 ? '（信控剩余 + SophTeam 专用）' : ''), 'layers')}
        ${statCard('欠费合计', fmtMoney(debt), debt > 0 ? 'bad' : '', '信控合计 ' + fmtMoney(credit) + (restricted > 0 ? `（受限 ${fmtMoney(restricted)}）` : ''), 'alert')}
        ${statCard('余额预警', alertCnt, alertCnt ? 'warn' : '', alertCnt ? 'API 可用余额 < 阈值' : '全部正常', 'clock')}`;
    drawTable();
    const m = $('balMeta');
    if (m) {
      if (meta && meta.kind === 'local') m.innerHTML = `<span title="浏览器本地缓存；点「刷新」重新拉取余额看板">本地缓存 · ${esc(fmtTimeShort(new Date(meta.savedAt || Date.now()).toISOString()))}</span>`;
      else if (meta && meta.kind === 'server-cached') m.textContent = '看板缓存 ' + fmtTime(meta.at).slice(11);
      else if (meta && meta.at) m.textContent = '更新于 ' + fmtTime(meta.at).slice(11);
      else m.textContent = '';
    }
  };
  const fetchBal = async forceDash => {
    const [d, dash, ov] = await Promise.all([
      api('/panel/api/balance'),
      api('/panel/api/dashboard' + (forceDash ? '?refresh=1' : '')).catch(() => null),
      api('/panel/api/overview').catch(() => null),
    ]);
    if (ov) lastOverview = ov;
    const nm = {}; ((ov && ov.accounts) || []).forEach(a => { nm[a.uid] = (a.nickname && a.nickname !== a.uid) ? a.nickname : ''; });
    return { savedAt: Date.now(), at: (dash && dash.cached_at) || new Date().toISOString(), cached: !!(dash && dash.cached), rows: (d && d.accounts) || [], dash: (dash && dash.accounts) || [], names: nm };
  };
  root.innerHTML = `
    <div id="balStats" class="stats">
      ${statCard('账号总可用余额', '—', '', '正在加载…', 'money')}
      ${statCard('充值余额合计', '—', '', '', 'chart')}
      ${statCard('赠送余额合计', '—', '', '', 'gift')}
      ${statCard('本月费用合计', '—', '', '', 'bill')}
      ${statCard('Team 额度合计', '—', '', '', 'layers')}
      ${statCard('欠费合计', '—', '', '', 'alert')}
      ${statCard('余额预警', '—', '', '', 'clock')}
    </div>
    <div class="box">
      <header><h3>${S().money}账号余额</h3><span class="grow"></span>
        <button class="btn sec sm" id="balReloadBtn" data-act="bal-reload" title="重新拉取余额与数据看板（跳过服务端缓存）">${S().refresh}刷新</button>
        <button class="btn sm" data-act="bal-refresh" title="向后台上游刷新全部账号余额">${S().refresh}同步全部账号余额</button></header>
      <div class="toolbar">
        <div class="search w-lg">${S().search}<input type="text" data-bal-q placeholder="搜索账号 UID / 昵称 / 信控范围" value="${esc(st.q || '')}"></div>
        ${sel('data-bal-bal', BAL_FILTER_OPTS, st.bal)}
        ${sel('data-bal-scope', BAL_SCOPE_OPTS, st.scope)}
        <span class="grow"></span>
        <span class="hint" id="balCount"></span>
        <span class="hint" id="balMeta"></span>
        <button class="btn ghost sm" data-act="bal-clear-filters">清空筛选</button>
      </div>
      <div id="balTable"><div class="empty"><span class="spin"></span><span>正在加载余额看板…</span></div></div>
    </div>`;
  root._balFilter = drawTable;
  const el = root.querySelector('[data-bal-q]');
  if (el) el.addEventListener('input', () => { st.q = el.value; st.page = 1; applyData(rows, dashRows, names, __balMeta); });
  root.querySelectorAll('[data-bal-bal],[data-bal-scope]').forEach(selEl => {
    selEl.addEventListener('change', () => {
      if (selEl.matches('[data-bal-bal]')) st.bal = selEl.value;
      if (selEl.matches('[data-bal-scope]')) st.scope = selEl.value;
      st.page = 1;
      applyData(rows, dashRows, names, __balMeta);
    });
  });
  const gen = (root._balGen = (root._balGen || 0) + 1);
  const loadData = async (forceDash, userInitiated) => {
    const btn = $('balReloadBtn');
    const meta = $('balMeta');
    if (userInitiated && btn) { btn.disabled = true; btn.innerHTML = '<span class="spin"></span>刷新中…'; }
    if (userInitiated && meta) meta.textContent = '正在向上游拉取余额看板…';
    try {
      const entry = await fetchBal(forceDash);
      if (currentView !== 'balance' || root._balGen !== gen) return;
      __balData = entry;
      balCacheSave(entry);
      applyData(entry.rows, entry.dash, entry.names, { kind: entry.cached && !forceDash ? 'server-cached' : 'fresh', at: entry.at, savedAt: entry.savedAt });
      if (userInitiated) toast('余额看板已刷新', 'ok');
    } catch (e) {
      if (currentView !== 'balance' || root._balGen !== gen) return;
      if (userInitiated) { toast('刷新失败：' + (e.message || e), 'err'); if (meta) meta.textContent = ''; }
      else if ($('balTable')) $('balTable').innerHTML = `<div class="notice warn">${S().alert}<div>加载余额看板失败：${esc(e.message || String(e))}</div></div>`;
    } finally {
      if (currentView === 'balance' && root._balGen === gen && btn) { btn.disabled = false; btn.innerHTML = S().refresh + '刷新'; }
      root._balBusy = false;
    }
  };
  root._balRefresh = async forceDash => {
    if (root._balBusy) return;
    root._balBusy = true;
    await loadData(!!forceDash, true);
  };
  // 本地/内存缓存优先：秒开；没有缓存才等接口（页面骨架已先渲染）。
  const mem = __balData || balCacheLoad();
  if (mem && Array.isArray(mem.rows)) {
    if (!__balData) __balData = mem;
    applyData(mem.rows, mem.dash || [], mem.names || {}, { kind: 'local', savedAt: mem.savedAt });
  } else {
    root._balBusy = true;
    await loadData(false, false);
  }
}

// 余额账号详情弹窗：数据看板 + 余额流水 + 阈值设置。
async function openBalanceDetail(uid) {
  const a = ((lastOverview && lastOverview.accounts) || []).find(x => x.uid === uid) || {};
  const nm = a.nickname && a.nickname !== uid ? a.nickname : uid;
  openModalWide('余额详情 · ' + nm, `<div id="balDetailBody"><div class="empty"><span class="spin"></span><span>正在加载…</span></div></div>`, null, 'bal-modal');
  drawBalanceDetail(uid);
}
async function drawBalanceDetail(uid) {
  const box = $('balDetailBody');
  if (!box) return;
  try {
    const [bal, dash] = await Promise.all([
      api('/panel/api/accounts/' + encodeURIComponent(uid) + '/balance').catch(() => null),
      api('/panel/api/dashboard').catch(() => null),
    ]);
    const b = (bal && bal.balance) || null;
    const dr = dash && (dash.accounts || []).find(r => r.uid === uid);
    const db = dr && dr.dashboard;
    const creditRemain = b ? Math.max(0, (+b.creditLimit || 0) - (+b.currentDebt || 0)) : 0;
    const scopeLabel = creditScopeLabel(b && b.creditLimitScope);
    const creditUsable = creditUsableForAPI(b);
    const hasCredit = !!(b && (+b.creditLimit || 0) > 0);
    const creditCls = b && b.creditLimitLocked ? 'bad' : (hasCredit && !creditUsable ? 'warn' : (b && b.currentDebt ? 'bad' : ''));
    const creditSub = b ? (b.creditLimitLocked
      ? '已锁定 · 欠费 ' + fmtMoney(b.currentDebt)
      : (hasCredit && !creditUsable
        ? '仅 ' + scopeLabel + ' 可用 · API 不可用 · 剩余 ' + fmtMoney(creditRemain)
        : 'API 可用（已计入余额） · 剩余 ' + fmtMoney(creditRemain) + ' · 范围 ' + scopeLabel)) : '';
    box.innerHTML = `
      <div class="stats" style="margin-bottom:14px">
        ${statCard('API 可用余额', b ? fmtMoney(usableBalance(b)) : '—', (isBalanceAlert(b) ? 'bad' : 'accent'), b ? balanceBreakdownText(b) : '', 'money')}
        ${statCard('充值余额', b ? fmtMoney(b.currentBalanceWithoutGift) : '—', '', '赠送 ' + (b ? fmtMoney(b.currentGiftBalance) : '—'), 'chart')}
        ${statCard('信控额度', b ? fmtMoney(b.creditLimit) : '—', creditCls, creditSub, 'shield')}
        ${statCard('提醒阈值', b ? fmtMoney(b.balanceThreshold) : '—', '', b && b.securityDeposit ? '保证金 ' + fmtMoney(b.securityDeposit) : '', 'clock')}
      </div>
      ${db ? `<div class="acc-card">
        <div class="t">${S().chart}数据看板<span class="grow"></span><span class="hint">账户侧 billing_board</span></div>
        <div class="stats" style="margin-bottom:0">
          ${statCard('本月费用', fmtMoney(db.curMonthFee), 'accent', '上月 ' + fmtMoney(db.lastMonthFee), 'money')}
          ${statCard('今日费用', fmtMoney(db.todayFee), '', '昨日 ' + fmtMoney(db.yesterdayFee), 'chart')}
          ${statCard('预测月末', fmtMoney(db.estimateMonthFee), '', '', 'chart')}
          ${statCard('本月 Tokens', fmtNum(db.curMonthTokens), '', '上月 ' + fmtNum(db.lastMonthTokens), 'pulse')}
          ${statCard('活跃 Key', db.liveApiKeys ?? 0, '', '', 'key')}
        </div></div>` : ''}
      <div class="acc-card">
        <div class="t">${S().shield}额度构成</div>
        <div class="kv">
          <div class="k">API 可用余额</div><div class="v mono"><b>${b ? fmtMoney(usableBalance(b)) : '—'}</b></div>
          <div class="k">充值余额</div><div class="v mono">${b ? fmtMoney(b.currentBalanceWithoutGift) : '—'}</div>
          <div class="k">赠送余额</div><div class="v mono">${b ? fmtMoney(b.currentGiftBalance) : '—'}</div>
          <div class="k">信控额度</div><div class="v mono">${b ? fmtMoney(b.creditLimit) : '—'} ${hasCredit ? (b.creditLimitLocked ? '<span class="tag bad">已锁定</span>' : (creditUsable ? '<span class="tag ok">API 可用 · 已计入余额</span>' : `<span class="tag warn">仅 ${esc(scopeLabel)} 可用 · API 不可用</span>`)) : ''}</div>
          <div class="k">信控范围</div><div class="v">${esc(scopeLabel)}</div>
          <div class="k">信控剩余</div><div class="v mono">${b ? fmtMoney(creditRemain) : '—'}</div>
          <div class="k">当前欠费</div><div class="v mono">${b ? fmtMoney(b.currentDebt) : '—'}</div>
          <div class="k">SophTeam 专用余额</div><div class="v mono">${b ? fmtMoney(b.sophteamOnlyBalance) : '—'} ${b && (+b.sophteamOnlyBalance || 0) > 0 ? '<span class="tag warn">仅 SophTeam 可用 · 不计入 API 余额</span>' : ''}</div>
          <div class="k">Team 可用额度</div><div class="v mono"><b>${b ? fmtMoney(teamQuota(b)) : '—'}</b> ${b && teamQuota(b) > 0 ? '<span class="tag ok">Team 桥可用</span>' : '<span class="hint">无 Team 专属额度</span>'}</div>
          <div class="k">保证金</div><div class="v mono">${b ? fmtMoney(b.securityDeposit) : '—'}</div>
        </div>
      </div>
      <div class="acc-card">
        <div class="t">${S().sliders}余额提醒阈值</div>
        <div class="row">
          <input class="w-md mono" id="balThrInput" type="number" min="0" step="0.5" value="${b ? (b.balanceThreshold || 0) : DEFAULT_BAL_THRESHOLD}" placeholder="阈值">
          <button class="btn sm" data-act="bal-threshold-set" data-uid="${esc(uid)}">保存阈值</button>
          <span class="hint">API 可用余额（不含限 SophTeam 的信控额度，已扣欠费）低于阈值时触发预警</span>
        </div>
      </div>
      <div class="acc-card">
        <div class="t">${S().clock}余额流水</div>
        <div id="balFlowBox"><div class="empty"><span class="spin"></span><span>加载中…</span></div></div>
      </div>`;
    loadBalanceDetails(uid, 'balFlowBox', 20);
  } catch (e) {
    box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`;
  }
}
/* ── 视图：邀请奖励（全账号汇总 + 列表 + 详情 + 批量） ──────── */
async function viewInvite(root) {
  const st = qs('invite', { q: '', page: 1, size: 20, sort: 'token_balance', dir: 'desc' });
  root.innerHTML = `
    <div id="invStats"></div>
    <div class="box">
      <header>
        <h3>${S().gift}邀请奖励与签到</h3><span class="grow"></span>
        <button class="btn sec sm" data-act="inv-reload">${S().refresh}刷新数据</button>
        <button class="btn sm" data-act="inv-batch" data-op="do">${S().clock}批量签到</button>
        <button class="btn sec sm" data-act="inv-batch" data-op="claim">${S().gift}批量领取任务</button>
        <button class="btn sec sm" data-act="inv-batch" data-op="withdraw">${S().money}批量提现</button>
        <button class="btn sec sm" data-act="inv-batch" data-op="exchange">${S().money}批量兑换奖励金</button>
      </header>
      <div class="toolbar">
        <div class="search w-lg">${S().search}<input type="text" data-inv-q placeholder="搜索账号 UID / 昵称 / 邀请码" value="${esc(st.q || '')}"></div>
        <span class="grow"></span>
        <span class="hint" id="invMeta">签到领 Token · 邀请充值返 5% · 点击行查看详情</span>
        <button class="btn ghost sm" data-act="inv-clear-filters">清空筛选</button>
      </div>
      <div id="invTable"></div>
    </div>`;
  const q = root.querySelector('[data-inv-q]');
  if (q) q.addEventListener('input', () => { st.q = q.value; st.page = 1; filterInviteTable(); });
  // 本地/内存缓存优先：先渲染旧数据，避免等全账号聚合（曾 13 秒）；要更新点「刷新数据」。
  if (!__invRows.length) invCacheLoad();
  if (__invRows.length) { renderInviteStats(); filterInviteTable(); updateInviteMeta(); }
  else $('invTable').innerHTML = `<div class="empty"><span class="spin"></span><span>正在拉取邀请/签到数据…</span></div>`;
  if (!__invRows.length) await loadInviteOverview(st);
}

let __invRows = [], __invSummary = {}, __invCachedAt = '', __invSavedAt = 0, __invFromLocal = false;
const INV_CACHE_KEY = 's2a_invite_cache_v1';
function invCacheLoad() {
  try {
    const o = JSON.parse(localStorage.getItem(INV_CACHE_KEY) || 'null');
    if (o && Array.isArray(o.accounts) && o.accounts.length) {
      __invRows = o.accounts; __invSummary = o.summary || {}; __invCachedAt = o.cachedAt || '';
      __invSavedAt = o.savedAt || 0; __invFromLocal = true;
      return true;
    }
  } catch (e) {}
  return false;
}
function invCacheSave() {
  try {
    if (!__invRows.length) return;
    localStorage.setItem(INV_CACHE_KEY, JSON.stringify({ savedAt: Date.now(), accounts: __invRows, summary: __invSummary, cachedAt: __invCachedAt }));
  } catch (e) { /* 配额满/隐私模式忽略 */ }
}
// loadInviteOverview 拉全账号汇总；force=true 时带 ?refresh=1 让后端跳过缓存。
// 返回 true=成功 false=失败（调用方决定 toast）。
async function loadInviteOverview(st, force) {
  const box = $('invTable');
  if (!box) return false;
  if (!__invRows.length) box.innerHTML = `<div class="empty"><span class="spin"></span><span>正在拉取邀请/签到数据…</span></div>`;
  const meta = $('invMeta');
  if (meta && force) meta.textContent = '正在刷新邀请/签到数据…';
  try {
    const d = await api('/panel/api/invite' + (force ? '?refresh=1' : ''));
    __invRows = d.accounts || [];
    __invSummary = d.summary || {};
    __invCachedAt = d.cached_at || '';
    __invFromLocal = false; __invSavedAt = Date.now();
    invCacheSave();
    if (currentView === 'invite') { renderInviteStats(); filterInviteTable(); updateInviteMeta(d.cached); }
    return true;
  } catch (e) {
    if (currentView === 'invite' && box) box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`;
    return false;
  }
}

// updateInviteMeta 在工具栏 hint 显示「更新于 HH:mm · 缓存」/「本地缓存 · 保存于…」。
function updateInviteMeta(cached) {
  const el = $('invMeta');
  if (!el) return;
  const base = '签到领 Token · 邀请充值返 5% · 点击行查看详情';
  let t = '';
  if (__invFromLocal && __invSavedAt) t = ' · 本地缓存 · 保存于 ' + fmtTimeShort(new Date(__invSavedAt).toISOString());
  else if (__invCachedAt) t = ' · ' + (cached ? '缓存 ' : '更新于 ') + fmtTime(__invCachedAt).slice(11);
  el.textContent = base + t;
}
function renderInviteStats() {
  const s = __invSummary || {};
  const el = $('invStats');
  if (!el) return;
  el.innerHTML = `<div class="stats">
    ${statCard('可提现 Token 合计', fmtNum(s.token_balance || 0), 'accent', (s.token_accounts || 0) + ' 个账号有余额', 'pulse')}
    ${statCard('累计获得 Token', fmtNum(s.total_earned || 0), '', '已提现 ' + fmtNum(s.total_withdrawn || 0), 'chart')}
    ${statCard('累计奖励金合计', fmtMoney(s.total_reward || 0), '', '邀请充值奖励 5% 入账', 'money')}
    ${statCard('可兑换奖励金', fmtMoney(s.current_reward || 0), (s.current_reward > 0) ? 'ok' : '', (s.cur_reward_accounts || 0) + ' 个账号可兑换', 'gift')}
    ${statCard('今日已签到', (s.today_checked || 0) + ' / ' + (s.checkin_accounts || 0), (s.today_checked >= s.checkin_accounts && s.checkin_accounts > 0) ? 'ok' : 'warn', '全部账号中已签到', 'check')}
    ${statCard('可领取任务', s.claimable_tasks || 0, (s.claimable_tasks > 0) ? 'warn' : '', '+' + fmtNum(s.claimable_reward || 0) + ' Tokens', 'clock')}
  </div>`;
}
function invRowName(r) {
  return (r && r.nickname && r.nickname !== r.uid) ? r.nickname : (r ? r.uid : '');
}
function filterInviteTable() {
  const st = qs('invite', { q: '', page: 1, size: 20, sort: 'token_balance', dir: 'desc' });
  const box = $('invTable');
  if (!box) return;
  const kw = (st.q || '').trim().toLowerCase();
  const rows = __invRows.filter(r => !kw || [r.uid, invRowName(r), r.invite_code || ''].join(' ').toLowerCase().includes(kw));
  const cols = [
    { key: 'uid', label: '账号', sortable: true, sortVal: r => invRowName(r) + r.uid, render: r => { const nm = invRowName(r); return `<div><b>${hl(nm, kw)}</b>${r.error ? ` <span class="tag bad" title="${esc(r.error)}">失败</span>` : ''}</div>${nm !== r.uid ? `<div class="hint mono">UID ${hl(r.uid, kw)}</div>` : `<div class="hint">UID</div>`}`; } },
    { key: 'invite_code', label: '邀请码', mono: true, render: r => r.invite_code ? `<span class="mono">${esc(r.invite_code)}</span>` : '<span class="hint">—</span>' },
    { key: 'today_checked_in', label: '今日签到', sortable: true, sortVal: r => r.today_checked_in ? 1 : 0, render: r => r.today_checked_in ? `<span class="tag ok"><span class="p"></span>已签到</span><div class="hint">连续 ${r.continuous_days || 0} 天</div>` : `<span class="tag warn">未签到</span><div class="hint">连续 ${r.continuous_days || 0} 天</div>` },
    { key: 'token_balance', label: '可提现 Token', sortable: true, right: true, mono: true, sortVal: r => r.token_balance || 0, render: r => `<b>${fmtNum(r.token_balance || 0)}</b>` },
    { key: 'claimable_tasks', label: '可领任务', sortable: true, right: true, mono: true, sortVal: r => r.claimable_tasks || 0, render: r => (r.claimable_tasks || 0) > 0 ? `<span class="tag warn">${r.claimable_tasks} 个</span><div class="hint">+${fmtNum(r.claimable_reward || 0)}</div>` : '<span class="hint">—</span>' },
    { key: 'current_reward_amount', label: '可兑换奖励金', sortable: true, right: true, mono: true, sortVal: r => r.current_reward_amount || 0, render: r => (r.current_reward_amount || 0) > 0 ? `<b>${fmtMoney(r.current_reward_amount)}</b>` : '<span class="hint">—</span>' },
    { key: 'total_invite_count', label: '推荐 / 充值', sortable: true, right: true, mono: true, sortVal: r => r.total_invite_count || 0, render: r => `${r.total_invite_count || 0} / ${r.recharge_count || 0}` },
    { key: 'total_reward_amount', label: '累计奖励金', sortable: true, right: true, mono: true, sortVal: r => r.total_reward_amount || 0, render: r => fmtMoney(r.total_reward_amount || 0) },
    { key: 'ops', label: '', right: true, render: r => `<div class="gw-ops">${r.today_checked_in ? '' : `<button class="btn sec sm" data-act="chk-do" data-uid="${esc(r.uid)}">${S().check}签到</button>`}${(r.claimable_tasks || 0) > 0 ? `<button class="btn sec sm" data-act="inv-claim-one" data-uid="${esc(r.uid)}">领取</button>` : ''}${(r.token_balance || 0) > 0 ? `<button class="btn sec sm" data-act="chk-withdraw" data-uid="${esc(r.uid)}">提现</button>` : ''}${(r.current_reward_amount || 0) > 0 ? `<button class="btn sec sm" data-act="reward-exchange" data-uid="${esc(r.uid)}">兑换</button>` : ''}<button class="btn sec sm" data-act="inv-open" data-uid="${esc(r.uid)}">详情</button></div>` },
  ];
  box.innerHTML = clientTable(rows, cols, st, kw, { empty: '暂无账号', rowClick: true, rowKey: 'uid' });
}

// 详情弹窗：单账号签到 + 邀请（复用单账号接口）
async function openInviteDetail(uid) {
  const a = __invRows.find(x => x.uid === uid) || {};
  const nm = invRowName(a);
  openModalWide('邀请与签到 · ' + nm, `<div id="invDetailBody"><div class="empty"><span class="spin"></span><span>正在加载…</span></div></div>`, null, 'inv-modal');
  await drawInviteDetail(uid);
}

async function drawInviteDetail(uid) {
  const box = $('invDetailBody');
  if (!box) return;
  box.innerHTML = `<div class="empty"><span class="spin"></span><span>正在加载…</span></div>`;
  try {
    const [w, inv, pg] = await Promise.all([
      api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin'),
      api('/panel/api/accounts/' + encodeURIComponent(uid) + '/invite?page=1&size=20'),
      api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin/transactions?page=0&size=20').catch(() => ({})),
    ]);
    window.__exchangeMax = inv.current_reward_amount || 0;
    const d = (w && w.checkIn) || {};
    const recs = inv.records || [];
    const cards = inv.cards || [];
    const copyBtn = (val, label) => `<button class="btn sec sm" data-act="inv-copy" data-val="${esc(val)}">${S().copy}${label}</button>`;
    box.innerHTML = `
      <div class="stats" style="margin-bottom:14px">
        ${statCard('可提现 Token', fmtNum(d.tokenBalance ?? 0), 'accent', '签到/任务赚取', 'pulse')}
        ${statCard('累计获得', fmtNum(d.totalEarned ?? 0), '', '已提现 ' + fmtNum(d.totalWithdrawn ?? 0), 'chart')}
        ${statCard('连续签到', (d.currentContinuousDays ?? 0) + ' 天', d.todayCheckedIn ? 'ok' : 'warn', d.todayCheckedIn ? '今日已签到' : '今日未签到', 'clock')}
        ${statCard('累计签到', (d.totalCheckInDays ?? 0) + ' 天', '', d.lastCheckInDate ? '最近 ' + d.lastCheckInDate : '', 'check')}
        ${statCard('累计奖励金', fmtMoney(inv.total_reward_amount || 0), '', '可兑换 ' + fmtMoney(inv.current_reward_amount || 0), 'money')}
        ${statCard('推荐人数', inv.total_invite_count || 0, '', '本月 ' + (inv.month_invite_count || 0) + ' · 充值 ' + (inv.recharge_count || 0), 'user')}
      </div>
      <div class="grid-2" style="margin-bottom:14px">
        <div class="acc-card" style="margin:0">
          <div class="t">${S().key}邀请码 / 邀请链接</div>
          <div class="inv-code-box" style="margin-bottom:8px">
            <span class="mono inv-code">${esc(inv.invite_code || '—')}</span>
            ${copyBtn(inv.invite_code || '', '复制邀请码')}
          </div>
          <div class="inv-code-box">
            <span class="mono inv-url" title="${esc(invLink(inv))}">${esc(invLink(inv))}</span>
            ${copyBtn(invLink(inv), '复制链接')}
          </div>
          <div class="hint" style="margin-top:6px">好友用该链接充值金额的 5% 计入奖励金</div>
        </div>
        <div class="acc-card" style="margin:0">
          <div class="t">${S().money}快捷操作</div>
          <div class="row" style="flex-wrap:wrap">
            <button class="btn sm" data-act="chk-do" data-uid="${esc(uid)}" ${d.todayCheckedIn ? 'disabled' : ''}>${d.todayCheckedIn ? S().check + '今日已签到' : S().plus + '立即签到'}</button>
            <button class="btn sec sm" data-act="chk-claim-all" data-uid="${esc(uid)}">${S().gift}一键领取任务</button>
            <button class="btn sec sm" data-act="chk-withdraw" data-uid="${esc(uid)}" ${d.tokenBalance > 0 ? '' : 'disabled'}>${S().money}Token 提现</button>
            <button class="btn sec sm" data-act="reward-exchange" data-uid="${esc(uid)}" ${(inv.current_reward_amount || 0) > 0 ? '' : 'disabled'}>${S().gift}兑换奖励金</button>
          </div>
          <div class="hint" style="margin-top:8px">${d.nextMilestone ? `下一里程碑：连续 ${esc(d.nextMilestone.days)} 天 +${fmtNum(d.nextMilestone.reward)} Tokens（还差 ${esc(d.nextMilestone.remainingDays)} 天）` : ''}</div>
        </div>
      </div>
      ${renderCheckinCalendar(d.monthlyCalendar || [])}
      ${renderCheckinTasks(uid, (w.dailyTasks && w.dailyTasks.tasks) || [])}
      <div class="box" style="margin-bottom:14px">
        <header><h3>${S().list}邀请记录</h3><span class="grow"></span><span class="hint">共 ${inv.record_total || 0} 条</span></header>
        <div class="tbl-wrap">${recs.length ? `<table><thead><tr><th>日期</th><th>状态</th><th>被邀请人</th><th class="right">好友充值</th><th class="right">奖励金额</th></tr></thead><tbody>
          ${recs.map(r => `<tr>
            <td class="mono hint">${esc(fmtTime(r.created_at))}</td>
            <td>${statusTag(r.recharge_status)}</td>
            <td>${esc(r.phone_number || r.email || '—')}</td>
            <td class="mono right">${r.recharge_amount ? '¥' + esc(r.recharge_amount) : '—'}</td>
            <td class="mono right">${r.invite_reward_amount ? '¥' + esc(r.invite_reward_amount) : '—'}</td>
          </tr>`).join('')}</tbody></table>` : `<div class="empty">${S().empty}<span>暂无邀请记录</span></div>`}</div>
      </div>
      <div class="box" style="margin-bottom:14px">
        <header><h3>${S().money}我的充值卡</h3><span class="grow"></span><span class="hint">共 ${inv.card_total || 0} 张</span></header>
        <div class="tbl-wrap">${cards.length ? `<table><thead><tr><th>日期</th><th>状态</th><th class="right">面值</th><th>卡密</th></tr></thead><tbody>
          ${cards.map(c => `<tr>
            <td class="mono hint">${esc(fmtTime(c.created_at))}</td>
            <td>${cardStatusTag(c.consume_status)}</td>
            <td class="mono right">${c.denomination ? '¥' + esc(c.denomination) : '—'}</td>
            <td class="mono hint">${esc(c.card_key || '—')}</td>
          </tr>`).join('')}</tbody></table>` : `<div class="empty">${S().empty}<span>暂无充值卡</span></div>`}</div>
      </div>
      <div class="box" style="margin-bottom:0">
        <header><h3>${S().list}Token 流水</h3><span class="grow"></span><span class="hint" id="chkTxnMeta"></span></header>
        <div id="chkTxnBox" class="tbl-wrap"></div>
      </div>`;
    renderCheckinTxns(pg || {});
  } catch (e) {
    box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`;
  }
}

// invLink 邀请链接：优先用 SOPHTEAM 站点的 ?invite=<邀请码> 格式（与官网 ?code= 等价可用）。
function invLink(d) {
  if (d && d.invite_code) return 'https://sophteam.sophnet.com/?invite=' + encodeURIComponent(d.invite_code);
  return (d && d.invite_url) || '';
}
/* ── 签到领 Token ─────────────────────────────────────── */
function renderCheckinCalendar(days) {
  if (!days.length) return '';
  const cells = days.map(dd => `<div class="chk-day ${dd.checkedIn ? 'on' : ''}" title="${esc(dd.date)}${dd.reward ? ' · +' + fmtNum(dd.reward) + ' Tokens' : ''}">
    <span class="dn">${esc(String(Number(dd.date.slice(8, 10))))}</span>
    <span class="dot">${dd.checkedIn ? '✓' : ''}</span></div>`).join('');
  return `<div class="acc-card" style="margin-bottom:14px"><div class="t">${S().clock}本月签到日历</div><div class="chk-cal">${cells}</div></div>`;
}
function renderCheckinTasks(uid, tasks) {
  if (!tasks.length) return '';
  return `<div class="acc-card" style="margin-bottom:14px"><div class="t">${S().list}每日任务</div>
    <div class="tbl-wrap"><table><thead><tr><th>任务</th><th>进度</th><th class="right">奖励</th><th>状态</th><th></th></tr></thead><tbody>
    ${tasks.map(t => `<tr>
      <td><b>${esc(t.taskName)}</b><div class="hint mono">${esc(t.taskKey)}</div></td>
      <td class="mono">${t.currentProgress || 0} / ${t.threshold || 0}</td>
      <td class="mono right">+${fmtNum(t.rewardTokens || 0)}</td>
      <td>${t.rewarded ? '<span class="tag ok">已领取</span>' : t.completed ? '<span class="tag warn">可领取</span>' : '<span class="tag">未完成</span>'}</td>
      <td>${t.completed && !t.rewarded ? `<button class="btn sm" data-act="chk-claim" data-uid="${esc(uid)}" data-key="${esc(t.taskKey)}">领取</button>` : ''}</td>
    </tr>`).join('')}</tbody></table></div></div>`;
}
function openExchangeModal(uid) {
  const cur = window.__exchangeMax || 0;
  const row = __invRows.find(x => x.uid === uid);
  const max = (row && row.current_reward_amount != null && cur <= 0) ? row.current_reward_amount : cur;
  const root = $('overlayRoot');
  root.innerHTML = `<div class="modal-wrap" data-ovl>
    <div class="modal modal-wide">
      <div class="mhead"><h3>${S().money}兑换奖励金</h3><span style="flex:1"></span><button class="icon-btn" data-ovl-close aria-label="关闭">${S().x}</button></div>
      <div class="mbody">
        <div class="notice" style="margin-bottom:12px">${S().info}<div>可兑换奖励金 <b>¥${(max || 0).toFixed(2)}</b>。兑换到余额即时入账；兑换充值卡会生成卡密。</div></div>
        <div class="mfrow">
          <div class="field"><label>兑换金额（元）</label><input id="exAmount" type="number" min="0" step="0.01" max="${max}" value="${max ? max.toFixed(2) : ''}" placeholder="0.00"></div>
          <div class="field"><label>兑换到</label><select id="exType" style="width:100%"><option value="balance">账号余额</option><option value="prepaid-card">充值卡</option></select></div>
        </div>
        <div class="acts"><button class="btn sec" data-ovl-close>取消</button><button class="btn" data-act="reward-exchange-go" data-uid="${esc(uid)}">确认兑换</button></div>
      </div>
    </div></div>`;
  setTimeout(() => { const i = $('exAmount'); if (i) i.focus(); }, 30);
}
async function doRewardExchange(uid) {
  const inp = $('exAmount'), typ = $('exType');
  const amt = Number(inp && inp.value);
  if (!(amt > 0)) { toast('请输入大于 0 的金额', 'err'); return; }
  try {
    await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/reward/exchange', { method: 'POST', body: JSON.stringify({ amount: amt, type: typ ? typ.value : 'balance' }) });
    toast('兑换成功', 'ok');
    overlayDirty = false;
    closeOverlay();
    await refreshInviteAfterAction(uid);
  } catch (e) { toast(e.message || '兑换失败', 'err'); }
}

function renderCheckinTxns(pg) {
  const rows = pg.content || [];
  const total = pg.total_elements ?? rows.length;
  const meta = document.getElementById('chkTxnMeta');
  if (meta) meta.textContent = '共 ' + total + ' 条' + (pg.total_pages > 1 ? ' · 第 ' + ((pg.page_number || 0) + 1) + ' / ' + pg.total_pages + ' 页' : '');
  const box = document.getElementById('chkTxnBox');
  if (!box) return;
  if (!rows.length) { box.innerHTML = `<div class="empty">${S().empty}<span>暂无 Token 流水</span></div>`; return; }
  box.innerHTML = `<table><thead><tr><th>时间</th><th>说明</th><th>类型</th><th class="right">变动</th><th class="right">变动后</th></tr></thead><tbody>
    ${rows.map(x => `<tr>
      <td class="mono hint">${esc(fmtTime(x.created_at))}</td>
      <td>${esc(x.description || '—')}</td>
      <td><span class="tag">${esc(x.type || '—')}</span></td>
      <td class="mono right" style="color:${x.amount >= 0 ? 'var(--ok)' : 'var(--bad)'}">${x.amount >= 0 ? '+' : '-'}${fmtNum(Math.abs(x.amount || 0))}</td>
      <td class="mono right">${fmtNum(x.balance_after || 0)}</td>
    </tr>`).join('')}</tbody></table>`;
}

// refreshInviteAfterAction 操作后刷新列表 + 详情弹窗（若开着）
async function refreshInviteAfterAction(uid) {
  if (currentView === 'invite') await loadInviteOverview(qs('invite', { q: '', page: 1, size: 20, sort: 'token_balance', dir: 'desc' }));
  const db = $('invDetailBody');
  if (db && uid) await drawInviteDetail(uid);
}

// 批量操作：do 签到 / claim 领取任务 / withdraw 提现 / exchange 兑换奖励金
async function runInviteBatch(op) {
  const label = { do: '全部账号今日签到', claim: '全部账号领取可领取的任务', withdraw: '全部账号 Token 提现到余额', exchange: '全部账号奖励金兑换' }[op] || op;
  let body = undefined;
  if (op === 'exchange') {
    // 批量兑换：默认到余额，弹确认
    if (!(await confirmModal('批量兑换奖励金', '把所有账号的可兑换奖励金一键兑换到各自账号余额，确认继续？', '全部兑换', false))) return;
    body = JSON.stringify({ type: 'balance' });
  } else {
    if (!(await confirmModal('批量操作', '确认对全部账号执行「' + label + '」？', '确认', false))) return;
  }
  const path = { do: '/panel/api/checkin/do-all', claim: '/panel/api/checkin/task/claim-all', withdraw: '/panel/api/checkin/withdraw-all', exchange: '/panel/api/reward/exchange-all' }[op];
  if (!path) return;
  try {
    const pv = await runBatchTask(path, body || '{}', label);
    if (!pv) return; // 取消/收起/失败：进度区已展示错误
    const rows = pv.results || [];
    let amount = 0, reward = 0;
    for (const x of rows) { amount += x.amount || 0; reward += x.reward || 0; }
    const fail = pv.failed || 0;
    let msg = '完成：成功 ' + (pv.ok || 0) + ' / 失败 ' + fail + (pv.skipped ? ' / 跳过 ' + pv.skipped : '');
    if (op === 'exchange' && reward > 0) msg += '，兑换 ¥' + Number(reward).toFixed(2);
    else if ((op === 'do' || op === 'claim' || op === 'withdraw') && amount > 0) msg += '，+' + fmtNum(amount) + ' Tokens';
    toast(msg, fail ? 'err' : 'ok');
    await loadInviteOverview(qs('invite', { q: '', page: 1, size: 20, sort: 'token_balance', dir: 'desc' }));
  } catch (e) {
    toast(e.message || '批量操作失败', 'err');
  }
}
function statusTag(s) {
  if (!s) return '<span class="hint">—</span>';
  return /充值|成功|完成|SUCCESS|PAID/i.test(s) ? `<span class="tag ok">${esc(s)}</span>` : `<span class="tag">${esc(s)}</span>`;
}
function cardStatusTag(s) {
  if (!s) return '<span class="hint">—</span>';
  return /已使用|已消费|USED/i.test(s) ? `<span class="tag warn">${esc(s)}</span>` : `<span class="tag ok">${esc(s)}</span>`;
}

/* ── 视图：运行日志 ───────────────────────────────────── */
async function viewLogs(root) {
  const st = qs('logs', { page: 1, size: 50, sort: 'time', dir: 'desc', q: '', ch: '' });
  const d = await api('/panel/api/logs');
  const chOpts = [['', '全部频道'], ['sys', 'sys'], ['chat', 'chat'], ['task', 'task']];
  root.innerHTML = `<div class="box"><header><h3>${S().terminal}运行日志</h3><span class="grow"></span>
      <button class="btn sec sm" data-act="log-reload">${S().refresh}刷新</button></header>
    <div class="toolbar">
      <div class="search w-md">${S().search}<input type="text" data-log-q placeholder="搜索日志内容" value="${esc(st.q || '')}"></div>
      ${sel('data-log-ch', chOpts, st.ch || '', 'w-sm')}
      <span class="grow"></span>
      <button class="btn ghost sm" data-act="log-clear-filters">清空筛选</button>
    </div>
    <div id="logBody"></div></div>`;
  const allLogs = (d.logs || []).map((l, i) => ({ i, ts: l.ts, ch: l.ch || 'sys', text: l.text || '' }));
  // 只重绘 #logBody（筛选/搜索/翻页/改条数都是），不重绘整个视图，输入框不失焦
  const draw = () => {
    if (!$('logBody')) return; // 视图已切走（延迟 debounce 触发）时丢弃
    const kw = (st.q || '').trim().toLowerCase();
    let logs = allLogs.slice();
    if (st.ch) logs = logs.filter(l => l.ch === st.ch);
    if (kw) logs = logs.filter(l => (l.text + ' ' + l.ch).toLowerCase().includes(kw));
    if (st.sort === 'time' && st.dir === 'asc') logs.reverse();
    const total = logs.length;
    const pages = Math.max(1, Math.ceil(total / st.size));
    if (st.page > pages) st.page = pages;
    if (st.page < 1) st.page = 1;
    const paged = logs.slice((st.page - 1) * st.size, st.page * st.size);
    const chCls = c => /err|fail|fatal|panic/i.test(c) ? 'err' : (/warn/i.test(c) ? 'warn' : '');
    $('logBody').innerHTML = paged.length ? `<div class="feed">${paged.map(l => `<div class="l"><span class="ts">${esc(fmtTimeSec(l.ts))}</span><span class="ch ${chCls(l.ch)}">${esc(l.ch)}</span><span class="tx">${hl(l.text, kw)}</span></div>`).join('')}</div>
      <div class="pager"><span>共 ${total} 条 · 第 ${st.page} / ${pages} 页</span><span class="grow"></span><select data-tpsize>${[25, 50, 100, 200].map(s => `<option value="${s}" ${s === st.size ? 'selected' : ''}>${s} 条/页</option>`).join('')}</select><button data-tpage="${st.page - 1}" ${st.page <= 1 ? 'disabled' : ''}>‹ 较新</button><button data-tpage="${st.page + 1}" ${st.page >= pages ? 'disabled' : ''}>较旧 ›</button></div>`
      : `<div class="empty">${S().empty}<span>暂无日志</span></div>`;
  };
  root._logDraw = draw;
  {
    const lq = root.querySelector('[data-log-q]');
    const lc = root.querySelector('[data-log-ch]');
    if (lq) lq.addEventListener('input', () => { st.q = lq.value; st.page = 1; debounce('log-filter', draw, 150); });
    if (lc) lc.addEventListener('change', () => { st.ch = lc.value; st.page = 1; draw(); });
  }
  draw();
}

/* ── 视图：可视化系统设置 ─────────────────────────────── */
/* 每组：{ key, title, desc, icon, fields:[...] }
   字段 type: text | number | float | duration | select | switch | secret | textarea
   field.path 用点分路径读写 config 对象。 */
const DUR_PRESETS = [
  ['1s', '1 秒'], ['10s', '10 秒'], ['30s', '30 秒'], ['60s', '1 分钟'], ['5m', '5 分钟'], ['10m', '10 分钟'], ['30m', '30 分钟'],
  ['1h', '1 小时'], ['2h', '2 小时'], ['6h', '6 小时'], ['12h', '12 小时'], ['24h', '1 天'],
];
const CFG_SCHEMA = [
  { key: 'server', title: '服务器与访问', desc: '监听地址、网关密钥和文件路径。部分字段修改后需重启生效。', icon: 'cloud', fields: [
    { path: 'listen', label: '监听地址', type: 'text', env: 'Q2A_LISTEN', desc: '形如 127.0.0.1:7867（仅本机）或 :7867（所有网卡）。', restart: true, placeholder: '127.0.0.1:7867' },
    { path: 'api_key', label: '网关 / 面板密钥', type: 'secret', env: 'Q2A_API_KEY', desc: '客户端调用 /v1/* 与登录面板都用这把 Key。留空 = 不鉴权（面板仅允许回环访问，监听非回环地址时必须设置）。' },
    { path: 'default_model', label: '默认模型', type: 'text', env: 'Q2A_DEFAULT_MODEL', desc: '请求缺 model 或写 auto 时使用。', placeholder: 'DeepSeek-Flash' },
    { path: 'auth_dir', label: '账号目录', type: 'text', env: 'Q2A_AUTH_DIR', desc: 'accounts/<uid>.json 所在目录。', restart: true },
    { path: 'state_file', label: '状态文件', type: 'text', env: 'Q2A_STATE_FILE', desc: '账号池状态、用量台账、请求归档的落盘基准路径。', restart: true },
  ] },
  { key: 'upstream', title: '上游连接与超时', desc: 'SophNet 三个接入面（推理 / 管理面 / 账户侧）的地址与超时时长。', icon: 'cloud', fields: [
    { path: 'upstream.llm_base', label: '推理基址', type: 'text', env: 'Q2A_LLM_BASE', desc: 'OpenAI 兼容推理网关。', placeholder: 'https://api.sophnet.com' },
    { path: 'upstream.manage_base', label: '管理面基址', type: 'text', env: 'Q2A_MANAGE_BASE', desc: 'open-apis：余额 / 定价 / 用量 / 账单。' },
    { path: 'upstream.account_base', label: '账户侧基址', type: 'text', env: 'Q2A_ACCOUNT_BASE', desc: '登录 / 组织 / 项目 / 建 Key / 账单。' },
    { path: 'upstream.user_agent', label: '出站 User-Agent', type: 'text', env: 'Q2A_USER_AGENT', desc: '请求上游时携带的 UA。' },
    { path: 'upstream.timeout_seconds', label: '请求超时', type: 'number', unit: '秒', min: 1, max: 3600, env: 'Q2A_TIMEOUT_SECONDS', desc: '非流式请求的总超时。' },
    { path: 'upstream.header_timeout_seconds', label: '响应头超时', type: 'number', unit: '秒', min: 1, max: 3600, env: 'Q2A_HEADER_TIMEOUT_SECONDS', desc: '等待上游返回响应头的上限。' },
    { path: 'upstream.idle_timeout_seconds', label: '流空闲超时', type: 'number', unit: '秒', min: 1, max: 3600, env: 'Q2A_IDLE_TIMEOUT_SECONDS', desc: '流式响应两帧之间允许的最长间隔。' },
  ] },
  { key: 'pool', title: '账号池调度与熔断', desc: '并发控制、失败熔断、降权与冷却策略。', icon: 'shield', fields: [
    { path: 'pool.max_in_flight', label: '单账号最大在途', type: 'number', unit: '个', min: 0, max: 64, env: 'Q2A_MAX_IN_FLIGHT', desc: '同一账号同时处理的请求数上限。' },
    { path: 'pool.breaker_threshold', label: '熔断阈值', type: 'number', unit: '次', min: 1, max: 100, desc: '连续错误达到该次数后熔断该账号。' },
    { path: 'pool.breaker_cooldown', label: '熔断冷却基数', type: 'duration', desc: '首次熔断的最小冷却时长；后续连续熔断按冷却阶梯（15s→30s→1m→…→12h）递增，成功请求清零。' },
    { path: 'pool.degrade_threshold', label: '降权阈值', type: 'number', unit: '次', min: 1, max: 100, desc: '连续限流/降权达到该次数后进入冷却。' },
    { path: 'pool.degrade_cooldown', label: '降权冷却基数', type: 'duration', desc: '降权冷却的最小时长；连续降权同样按冷却阶梯递增。' },
    { path: 'pool.selection_strategy', label: '选号策略', type: 'select', options: [['lru', '最久未使用（均衡轮转，默认）'], ['balance_high', '余额最多优先'], ['balance_low', '余额最少优先（清尾款）']], desc: '在「在途最少、模型支持、优先消耗、有 API Key」之后决定选哪个账号：lru 选最久没用的；balance_high 选已知可用余额最多的；balance_low 选已知可用余额最少（>0）的。余额快照未知/过期的账号排在最后。' },
    { path: 'pool.skip_empty_balance', label: '跳过余额不足账号', type: 'switch', desc: '余额保护：已知且未过期的 API 可用余额 ≤ 0 的账号不参与选号（避免必吃 402 冷却）；全部账号都为空时回退不过滤。' },
    { path: 'pool.balance_ttl', label: '余额快照有效期', type: 'duration', desc: '余额快照超过该时长视为未知（不参与保护与余额排序），建议大于余额刷新间隔。' },
  ] },
  { key: 'cooldown', title: '冷却策略', desc: '冷却一律按递增阶梯退避（软冷却 15s→30s→1m→3m→5m→10m→15m→30m→1h→3h→6h→12h；额度不足 402 从 1m 起），成功请求立即清零档位；冷却中账号过探测窗口后无健康候选时自动半开探测（成功恢复、失败继续递增）。', icon: 'clock', fields: [
    { path: 'cooldown.soft_rate_max', label: '软限流冷却封顶', type: 'duration', desc: '软冷却（429）单次冷却的最长时长（阶梯递增不超过该值）。' },
  ] },
  { key: 'retry', title: '换号重试', desc: '上游返回 400/422/429/5xx 等错误时在本地换号重试，不立即把错误抛给客户端。', icon: 'refresh', fields: [
    { path: 'retry.max_rotate', label: '普通错误尝试次数', type: 'number', unit: '次', min: 1, max: 20, env: 'Q2A_MAX_ROTATE', desc: '400/422/业务错误最多尝试几个账号（含首次，默认 8）。' },
    { path: 'retry.busy_rotate', label: '上游繁忙额外换号', type: 'number', unit: '次', min: 0, max: 20, env: 'Q2A_BUSY_ROTATE', desc: '429/5xx/网关超时/额度/凭证失效时在普通预算之外多试几个号（默认 6）。' },
    { path: 'retry.delay_ms', label: '换号退避基数', type: 'number', unit: '毫秒', min: 1, max: 10000, env: 'Q2A_RETRY_DELAY_MS', desc: '换号前的短退避（指数增长 + 随机抖动）。' },
    { path: 'retry.max_delay_ms', label: '单次退避上限', type: 'number', unit: '毫秒', min: 1, max: 30000, env: 'Q2A_RETRY_MAX_DELAY_MS', desc: '单次换号退避的最长等待。' },
  ] },
  { key: 'model_routing', title: '模型路由（高速变体优先）', desc: '请求基础模型时优先使用 <model>-highspeed 变体（若账号支持）。变体是独立计费模型（如 kimi/MiniMax highspeed 为 2 倍价），仅对白名单生效。', icon: 'pulse', fields: [
    { path: 'model_routing.prefer_highspeed', label: '启用高速变体优先', type: 'switch', desc: '开启后，请求白名单里的基础模型时，账号支持 <model>-highspeed 就发变体；不支持或两次失败则回落基础模型。' },
    { path: 'model_routing.highspeed_models', label: '白名单模型', type: 'list', desc: '基础模型 id（逗号分隔，大小写不敏感）；"*" 表示所有存在 -highspeed 变体的模型；留空 = 不启用。', placeholder: 'DeepSeek-V4.1-Flash-1214' },
    { path: 'model_routing.account_models_ttl_minutes', label: '账号模型探测间隔', type: 'number', unit: '分钟', min: 1, max: 1440, desc: '多久探测一次各账号可用模型（GET /v1/models），用于按模型能力选号。' },
  ] },
  { key: 'sophteam', title: 'Sophteam Team 桥', desc: '把仅 SophTeam 可用的额度（SOPHTEAM/SOPHTEAM_CODE 信控剩余 + sophteamOnlyBalance）通过 Sophteam Agent 接口包装成标准 OpenAI / Anthropic API。默认关闭；开启后只影响 sophteam/* 模型请求，普通模型路径完全不变。', icon: 'gift', fields: [
    { path: 'sophteam.enabled', label: '启用 Team 桥', type: 'switch', desc: '开启后 /v1/models 会多出 13 个 sophteam/* 模型（sophteam/peak、sophteam/tier-peak、sophteam/tier-professional、sophteam/tier-efficient、sophteam/glm-5.3、sophteam/qwen3.8-max、sophteam/deepseek-v4-pro、sophteam/qwen4-max-preview、sophteam/qwen3.8-flash、sophteam/kimi-k3.1-pro、sophteam/glm-5.3-flash、sophteam/deepseek-v4.1-flash-1017、sophteam/minimax-m3.1-flash）；关闭时请求 sophteam/* 返回 400 明确提示。' },
    { path: 'sophteam.only_mode', label: '仅 Team 模式（隔离测试）', type: 'switch', desc: '开启后只接受 sophteam/* 模型：普通模型与生图/音频/视频接口返回 503 sophteam_only_mode，/v1/models 只列 Team 模型。' },
    { path: 'sophteam.base_url', label: 'Sophteam 基址', type: 'text', desc: '默认 https://sophteam.sophnet.com', placeholder: 'https://sophteam.sophnet.com' },
    { path: 'sophteam.org_id', label: 'Sophteam 组织 ID', type: 'text', desc: 'digital-employee 的 server_id，默认 srv_sophteam。', placeholder: 'srv_sophteam' },
    { path: 'sophteam.timeout_seconds', label: '单次调用超时', type: 'number', unit: '秒', min: 5, max: 600, desc: '一次 Agent 调用（建临时会话→发消息→轮询→取回复）的总超时。' },
    { path: 'sophteam.poll_interval_ms', label: '轮询间隔', type: 'number', unit: '毫秒', min: 200, max: 10000, desc: '轮询 run 状态的间隔（默认 1000ms）。' },
    { path: 'sophteam.max_concurrency', label: '最大并发', type: 'number', unit: '个', min: 1, max: 16, desc: 'Team 桥同时处理的请求数上限。' },
    { path: 'sophteam.max_attempts', label: '最大尝试账号数', type: 'number', unit: '个', min: 1, max: 8, desc: '失败时最多换几个受限账号重试。' },
    { path: 'sophteam.account_uids', label: '账号白名单', type: 'list', desc: '可选：逗号分隔的 uid；非空时桥只使用这些账号（灰度 / 单账号验证）。留空 = 所有有受限额度的账号。', placeholder: '111263' },
    { path: 'sophteam.dedicated_agent', label: '专用 Agent 隔离', type: 'switch', desc: '开启后每个账号创建一个 Team 桥专用 Agent（名称见下）：模型/思考强度只改它，不与账号内置 Agent 的对话/设置混用；创建失败会退回内置 Agent。建议保持开启。' },
    { path: 'sophteam.agent_name', label: '专用 Agent 名称', type: 'text', desc: '按该名称查找/复用专用 Agent；留空默认 sophnet2api Bridge。', placeholder: 'sophnet2api Bridge' },
  ] },
  { key: 'schedule', title: '定时任务', desc: '余额与用量账单的周期刷新，以及余额刷新的并发节奏。', icon: 'refresh', fields: [
    { path: 'schedule.balance_refresh_enabled', label: '周期刷新余额', type: 'switch', desc: '开启后按设定间隔刷新组织余额。' },
    { path: 'schedule.balance_refresh_minutes', label: '余额刷新间隔', type: 'number', unit: '分钟', min: 1, max: 1440, env: 'Q2A_BALANCE_REFRESH_MINUTES', desc: '建议 5 ~ 30 分钟。' },
    { path: 'schedule.balance_refresh.concurrency', label: '刷新并发数', type: 'number', unit: '个', min: 1, max: 8, desc: '周期刷新余额时同时刷新多少个账号（上限 8）；面板手动「刷新全部余额」固定并发 8。' },
    { path: 'schedule.balance_refresh.gap_min_seconds', label: '账号间最小间隔', type: 'float', unit: '秒', min: 0, max: 300, step: 0.1, desc: '周期刷新时每个 worker 两次请求之间的最短停顿。' },
    { path: 'schedule.balance_refresh.gap_max_seconds', label: '账号间最大间隔', type: 'float', unit: '秒', min: 0, max: 300, step: 0.1, desc: '周期刷新时随机停顿上限，不能小于最小间隔。' },
  ] },
  { key: 'session', title: '会话粘性', desc: '同一会话的请求优先落到同一账号，命中缓存。', icon: 'layers', fields: [
    { path: 'session_sticky.enabled', label: '启用会话粘性', type: 'switch', desc: '' },
    { path: 'session_sticky.ttl', label: '粘性有效期', type: 'duration', desc: '同一会话保持粘到同一账号的时长。' },
    { path: 'session_sticky.gc_interval', label: '过期清理间隔', type: 'duration', desc: '清理过期会话记录的周期（修改后需重启）。', restart: true },
  ] },
  { key: 'prompt', title: '提示词处理', desc: '对 system prompt 的处理模式。', icon: 'list', fields: [
    { path: 'prompt.mode', label: '处理模式', type: 'select', env: 'Q2A_PROMPT_MODE', options: [['passthrough', '原样透传（passthrough）'], ['custom', '替换为自定义（custom）'], ['append', '追加到末尾（append）']], desc: 'custom / append 时需要指定提示词文件。' },
    { path: 'prompt.file', label: '提示词文件', type: 'text', env: 'Q2A_PROMPT_FILE', desc: '仅 custom / append 模式使用；空 = 使用内置默认提示词。', placeholder: '留空使用内置' },
  ] },
  { key: 'logging', title: '请求日志与归档', desc: '请求来源记录、JSONL 归档和保留策略。', icon: 'terminal', fields: [
    { path: 'logging.request_client_info', label: '记录客户端来源', type: 'switch', desc: '在请求事件中记录客户端 IP / UA。' },
    { path: 'logging.request_archive_enabled', label: '启用请求归档', type: 'switch', desc: '将请求事件按天写成 JSONL 分片（修改需重启）。', restart: true },
    { path: 'logging.request_archive_dir', label: '归档目录', type: 'text', desc: '留空 = 状态文件同级的 requests 目录（修改需重启）。', restart: true },
    { path: 'logging.request_archive_retention_days', label: '保留天数', type: 'number', unit: '天', min: 1, max: 365, desc: '超过天数的归档自动清理（修改需重启）。', restart: true },
    { path: 'logging.request_archive_max_mb', label: '归档大小上限', type: 'number', unit: 'MB', min: 1, max: 65536, desc: '超过上限后淘汰最旧分片（修改需重启）。', restart: true },
  ] },
];

let cfgOriginal = null;
let cfgData = null;

function getPath(obj, path) { return path.split('.').reduce((o, k) => (o == null ? undefined : o[k]), obj); }
function setPath(obj, path, val) {
  const ks = path.split('.'); let o = obj;
  for (let i = 0; i < ks.length - 1; i++) { if (o[ks[i]] == null) o[ks[i]] = {}; o = o[ks[i]]; }
  o[ks[ks.length - 1]] = val;
}
function cfgFieldValid(f, v) {
  if (f.type === 'number' || f.type === 'float') {
    if (v === '' || v == null) return f.min === undefined ? '' : '必填';
    const n = Number(v);
    if (isNaN(n)) return '必须是数字';
    if (f.min !== undefined && n < f.min) return '不能小于 ' + f.min;
    if (f.max !== undefined && n > f.max) return '不能大于 ' + f.max;
    if (f.type === 'number' && !Number.isInteger(n)) return '必须是整数';
  }
  return '';
}

function renderDurationEl(path, val) {
  const presets = DUR_PRESETS.slice();
  let opts = presets.map(p => `<option value="${p[0]}" ${p[0] === val ? 'selected' : ''}>${p[1]}</option>`).join('');
  if (val && !presets.some(p => p[0] === val)) opts += `<option value="${esc(val)}" selected>${esc(val)}（自定义）</option>`;
  return `<input type="text" data-cfg-text="${esc(path)}" value="${esc(val || '')}" placeholder="如 10m / 12h" style="width:110px">` +
    `<select data-cfg-dur="${esc(path)}" style="width:auto;flex:1"><option value="">选择预设…</option>${opts}</select>`;
}

function renderCfgField(f, cfg) {
  const val = getPath(cfg, f.path);
  const lbl = `<div class="lbl"><b>${esc(f.label)}</b><span class="key">${esc(f.path)}</span>${f.env ? `<span class="env">${esc(f.env)}</span>` : ''}${f.restart ? '<span class="tag warn">需重启</span>' : ''}</div>`;
  const desc = f.desc ? `<div class="desc">${esc(f.desc)}</div>` : '';
  let ctl = '', extra = '';
  if (f.type === 'switch') {
    ctl = `<div class="switch-row"><label class="switch"><input type="checkbox" data-cfg-sw="${esc(f.path)}" ${val ? 'checked' : ''}><i></i></label><span class="hint">${val ? '已开启' : '已关闭'}</span></div>`;
  } else if (f.type === 'duration') {
    ctl = `<div class="wrap-in">${renderDurationEl(f.path, val)}</div>`;
  } else if (f.type === 'select') {
    ctl = `<select data-cfg-sel="${esc(f.path)}">${(f.options || []).map(o => `<option value="${esc(o[0])}" ${o[0] === val ? 'selected' : ''}>${esc(o[1])}</option>`).join('')}</select>`;
  } else if (f.type === 'secret') {
    ctl = `<div class="wrap-in"><input type="password" data-cfg-in="${esc(f.path)}" value="${esc(val || '')}" autocomplete="off"><button class="btn sec sm" data-act="cfg-copy-secret" data-path="${esc(f.path)}">复制</button></div>`;
  } else if (f.type === 'number' || f.type === 'float') {
    extra = f.unit ? `<span class="unit">${esc(f.unit)}</span>` : '';
    ctl = `<div class="wrap-in"><input type="number" data-cfg-in="${esc(f.path)}" value="${val == null ? '' : esc(val)}" ${f.min !== undefined ? 'min="' + f.min + '"' : ''} ${f.max !== undefined ? 'max="' + f.max + '"' : ''} ${f.step ? 'step="' + f.step + '"' : ''}>${extra}</div>`;
  } else if (f.type === 'list') {
    ctl = `<input type="text" data-cfg-list="${esc(f.path)}" value="${esc(Array.isArray(val) ? val.join(', ') : (val || ''))}" placeholder="${esc(f.placeholder || '逗号分隔')}">`;
  } else {
    ctl = `<input type="${f.type === 'textarea' ? 'text' : 'text'}" data-cfg-in="${esc(f.path)}" value="${val == null ? '' : esc(val)}" placeholder="${esc(f.placeholder || '')}">`;
  }
  return `<div class="cfg-fld" data-fld="${esc(f.path)}">${lbl}${ctl}${desc}<div class="bad" data-bad="${esc(f.path)}"></div></div>`;
}

async function viewConfig(root) {
  const raw = await api('/panel/api/config');
  cfgData = JSON.parse(JSON.stringify(raw));
  cfgOriginal = JSON.stringify(cfgData);
  const cfg = cfgData;
  root.innerHTML = `<div id="sophStatus" class="cfg-card" style="display:none"></div><div id="cfgWrap">
    <div class="cfg-actions">
      <span id="cfgState" class="dirty-dot" hidden></span><span class="grow" id="cfgMsg">修改后点击保存，支持热生效的字段立即生效；标记「需重启」的字段重启进程后生效。</span>
      <button class="btn sec sm" data-act="cfg-reload">${S().refresh}重新加载</button>
      <button class="btn sec sm" data-act="cfg-reset">恢复已保存</button>
      <button class="btn sm" data-act="cfg-save" id="cfgSave">${S().check}保存配置</button>
    </div>
    ${CFG_SCHEMA.map(g => `<div class="cfg-card">
      <div class="ch"><div class="ic">${S()[g.icon] || S().gear}</div><div><h3>${esc(g.title)}</h3><p>${esc(g.desc)}</p></div><span class="grow"></span><button class="btn ghost sm" data-act="cfg-defaults" data-grp="${esc(g.key)}">恢复本组默认</button></div>
      <div class="cfg-grid">${g.fields.map(f => renderCfgField(f, cfg)).join('')}</div>
    </div>`).join('')}
    <details class="cfg-card"><summary style="padding:12px 16px;cursor:pointer;font-size:13px;font-weight:600">高级：直接编辑原始 JSON</summary><div class="body"><textarea id="cfgText" style="min-height:320px"></textarea><div class="row" style="margin-top:8px"><button class="btn sec sm" data-act="cfg-apply-json">将 JSON 应用到上方表单</button><span class="hint">仅补全未知字段或批量修改时使用；点击「保存配置」才会写入磁盘。</span></div></div></details></div>`;
  $('cfgText').value = JSON.stringify(cfg, null, 2);
  $('cfgState').hidden = true;
  bindCfgEvents($('cfgWrap'));
  loadSophteamStatus();
}

// loadSophteamStatus 系统设置页顶部：Sophteam Team 桥当前状态（受限账号数/额度/模型）。
async function loadSophteamStatus() {
  const box = $('sophStatus');
  if (!box) return;
  try {
    const d = await api('/panel/api/sophteam');
    const on = !!d.enabled;
    box.style.display = '';
    box.innerHTML = `<div class="ch"><div class="ic">${S().gift || S().gear}</div><div><h3>Sophteam Team 桥状态：${on ? '已启用' : '已关闭'}${d.only_mode ? ' · 仅 Team 模式' : ''}</h3>
      <p>受限账号 <b>${d.eligible_accounts || 0}</b> 个（其中普通余额 ≤ 0：${d.low_balance_accounts || 0} 个） · 受限额度合计 <b>${fmtMoney(d.restricted_total || 0)}</b> · 模型：${esc((d.models || []).join(' / ') || '—')}${(d.account_uids && d.account_uids.length) ? ' · 白名单：' + esc(d.account_uids.join(',')) : ''}</p></div></div>`;
  } catch (e) { box.style.display = 'none'; }
}

function cfgIsDirty() { return cfgData && cfgOriginal !== JSON.stringify(cfgData); }
function markCfgDirty() {
  const d = cfgIsDirty();
  if ($('cfgState')) $('cfgState').hidden = !d;
  if ($('cfgMsg')) $('cfgMsg').textContent = d ? '有未保存的修改。' : '修改后点击保存，支持热生效的字段立即生效；标记「需重启」的字段重启进程后生效。';
  if ($('cfgText')) $('cfgText').value = JSON.stringify(cfgData, null, 2);
}
function validateAllCfg() {
  let ok = true, first = null;
  CFG_SCHEMA.forEach(g => g.fields.forEach(f => {
    const el = document.querySelector(`[data-fld="${CSS.escape(f.path)}"]`);
    if (!el) return;
    const v = getPath(cfgData, f.path);
    const err = cfgFieldValid(f, v);
    el.classList.toggle('invalid', !!err);
    const bad = el.querySelector('[data-bad]');
    if (bad) bad.textContent = err || '';
    if (err) { ok = false; if (!first) first = f; }
  }));
  // 特殊：间隔上限 >= 下限
  const gapMin = getPath(cfgData, 'schedule.balance_refresh.gap_min_seconds');
  const gapMax = getPath(cfgData, 'schedule.balance_refresh.gap_max_seconds');
  if (ok && Number(gapMax) < Number(gapMin)) {
    ok = false;
    const el = document.querySelector('[data-fld="schedule.balance_refresh.gap_max_seconds"]');
    if (el) { el.classList.add('invalid'); const bad = el.querySelector('[data-bad]'); if (bad) bad.textContent = '最大间隔不能小于最小间隔'; el.scrollIntoView({ block: 'center', behavior: 'smooth' }); }
  }
  return ok;
}
function bindCfgEvents(root) {
  const onIn = e => {
    const t = e.target;
    if (t.matches('[data-cfg-in]')) { const p = t.dataset.cfgIn; setPath(cfgData, p, t.value); markCfgDirty(); const el = t.closest('[data-fld]'); const f = CFG_SCHEMA.flatMap(g => g.fields).find(x => x.path === p); const err = f ? cfgFieldValid(f, t.value) : ''; if (el) { el.classList.toggle('invalid', !!err); const bad = el.querySelector('[data-bad]'); if (bad) bad.textContent = err; } }
    else if (t.matches('[data-cfg-text]')) { const p = t.dataset.cfgText; setPath(cfgData, p, t.value.trim()); markCfgDirty(); }
    else if (t.matches('[data-cfg-list]')) { const p = t.dataset.cfgList; setPath(cfgData, p, t.value.split(/[,，\n]/).map(x => x.trim()).filter(Boolean)); markCfgDirty(); }
    else if (t.matches('[data-cfg-dur]')) { if (!t.value) return; const p = t.dataset.cfgDur; setPath(cfgData, p, t.value); const txt = root.querySelector(`[data-cfg-text="${CSS.escape(p)}"]`); if (txt) txt.value = t.value; markCfgDirty(); }
    else if (t.matches('[data-cfg-sel]')) { setPath(cfgData, t.dataset.cfgSel, t.value); markCfgDirty(); }
    else if (t.matches('[data-cfg-sw]')) { const p = t.dataset.cfgSw; setPath(cfgData, p, t.checked); markCfgDirty(); const row = t.closest('.switch-row'); if (row) { const h = row.querySelector('.hint'); if (h) h.textContent = t.checked ? '已开启' : '已关闭'; } }
  };
  root.addEventListener('input', onIn);
  root.addEventListener('change', onIn);
}
async function saveConfigUI() {
  if (!validateAllCfg()) { toast('有字段校验不通过，请修正后再保存', 'err'); return; }
  // 数字输入框的值是字符串，提交前转成 JSON number（后端 struct 字段是 int/float）。
  CFG_SCHEMA.forEach(g => g.fields.forEach(f => {
    if (f.type === 'number' || f.type === 'float') {
      const v = getPath(cfgData, f.path);
      if (typeof v === 'string' && v.trim() !== '' && !isNaN(Number(v))) setPath(cfgData, f.path, Number(v));
    }
  }));
  const btn = $('cfgSave'); if (btn) btn.disabled = true;
  try {
    const r = await api('/panel/api/config', { method: 'POST', body: JSON.stringify(cfgData) });
    cfgOriginal = JSON.stringify(cfgData);
    markCfgDirty();
    const rf = r.restart_fields || [];
    const msg = rf.length ? '已保存；以下字段需重启后生效：' + rf.join(', ') : '已保存并热生效';
    $('cfgMsg').textContent = msg;
    toast(msg, 'ok');
    // api_key 被改了：本地存的是旧 key 会立刻 401。同步为新值（留空则清掉并回门禁）。
    if (cfgData.api_key !== storedKey()) {
      if (cfgData.api_key) { saveKey(cfgData.api_key); toast('面板密钥已更新，已同步本机登录', 'ok'); }
      else { clearKey(); showGate('密钥已清空，面板不再需要鉴权'); }
    }
  } catch (e) { toast(e.message || String(e), 'err'); }
  finally { if (btn) btn.disabled = false; }
}
function resetGroupDefaults(grpKey) {
  const g = CFG_SCHEMA.find(x => x.key === grpKey);
  if (!g) return;
  // 默认值表来自 config.example（后端 Default()）；前端对已知字段内置。
  const DEF = {
    'listen': '127.0.0.1:7867', 'default_model': 'DeepSeek-Flash', 'auth_dir': './accounts', 'state_file': './data/state.json',
    'upstream.llm_base': 'https://api.sophnet.com', 'upstream.manage_base': 'https://www.sophnet.com/api/open-apis', 'upstream.account_base': 'https://sophnet.com', 'upstream.user_agent': 'sophnet2api-panel',
    'upstream.timeout_seconds': 120, 'upstream.header_timeout_seconds': 120, 'upstream.idle_timeout_seconds': 300,
    'pool.max_in_flight': 3, 'pool.breaker_threshold': 3, 'pool.breaker_cooldown': '10m',
    'pool.degrade_threshold': 5, 'pool.degrade_cooldown': '10m',
    'pool.selection_strategy': 'lru', 'pool.skip_empty_balance': true, 'pool.balance_ttl': '30m',
    'cooldown.soft_rate_max': '60s',
    'retry.max_rotate': 8, 'retry.busy_rotate': 6, 'retry.delay_ms': 250, 'retry.max_delay_ms': 2000,
    'model_routing.prefer_highspeed': true, 'model_routing.highspeed_models': ['DeepSeek-V4.1-Flash-1214'], 'model_routing.account_models_ttl_minutes': 60,
    'schedule.balance_refresh_enabled': true, 'schedule.balance_refresh_minutes': 5,
    'schedule.balance_refresh.concurrency': 1, 'schedule.balance_refresh.gap_min_seconds': 1, 'schedule.balance_refresh.gap_max_seconds': 2,
    'session_sticky.enabled': true, 'session_sticky.ttl': '30m', 'session_sticky.gc_interval': '5m',
    'sophteam.enabled': false, 'sophteam.only_mode': false, 'sophteam.base_url': 'https://sophteam.sophnet.com', 'sophteam.org_id': 'srv_sophteam',
    'sophteam.timeout_seconds': 120, 'sophteam.poll_interval_ms': 1000, 'sophteam.max_concurrency': 2, 'sophteam.max_attempts': 3, 'sophteam.account_uids': [],
    'sophteam.dedicated_agent': true, 'sophteam.agent_name': 'sophnet2api Bridge',
    'prompt.mode': 'passthrough', 'prompt.file': '',
    'logging.request_client_info': true, 'logging.request_archive_enabled': true, 'logging.request_archive_dir': '', 'logging.request_archive_retention_days': 7, 'logging.request_archive_max_mb': 64,
  };
  g.fields.forEach(f => { if (f.path in DEF) setPath(cfgData, f.path, DEF[f.path]); });
  rerenderCfg();
}
function rerenderCfg() {
  const wrap = $('cfgWrap'); if (!wrap || !cfgData) return;
  const cfg = cfgData;
  CFG_SCHEMA.forEach(g => {
    g.fields.forEach(f => {
      const el = wrap.querySelector(`[data-fld="${CSS.escape(f.path)}"]`); if (!el) return;
      el.outerHTML = renderCfgField(f, cfg);
    });
  });
  const ta = $('cfgText'); if (ta) ta.value = JSON.stringify(cfg, null, 2);
  const fresh = $('cfgWrap'); if (fresh) bindCfgEvents(fresh);
  const st = $('cfgState'); if (st) st.hidden = !cfgIsDirty();
  const msg = $('cfgMsg'); if (msg) msg.textContent = cfgIsDirty() ? '有未保存的修改。' : '修改后点击保存，支持热生效的字段立即生效；标记「需重启」的字段重启进程后生效。';
}
async function applyCfgJson() {
  try {
    const obj = JSON.parse($('cfgText').value);
    cfgData = obj;
    rerenderCfg();
    toast('已应用到表单（未保存）', '');
  } catch (e) { toast('JSON 格式错误：' + e.message, 'err'); }
}

/* ── 视图注册 ─────────────────────────────────────────── */
const VIEWS = {
  overview: viewOverview,
  accounts: viewAccounts,
  models: viewModels,
  usage: viewUsage,
  requests: viewRequests,
  billing: viewBilling,
  balance: viewBalance,
  invite: viewInvite,
  config: viewConfig,
  logs: viewLogs,
};

/* ── 门禁 ─────────────────────────────────────────────── */
function showGate(msg) {
  $('gate').hidden = false;
  $('gateMsg').textContent = msg || '';
  setTimeout(() => { const i = $('gateKey'); if (i) i.focus(); }, 30);
}
function hideGate() { $('gate').hidden = true; }
async function tryGate() {
  saveKey($('gateKey').value.trim());
  try { await api('/panel/api/overview'); hideGate(); switchView('overview'); }
  catch (e) { showGate('密钥无效'); clearKey(); }
}

/* ── 事件委托 ─────────────────────────────────────────── */
function pageStateFor(v) {
  // 当前视图在用的分页/排序状态对象（供通用分页控件修改）
  const s = QS[v];
  return s;
}
function onTableSort(key) {
  const st = pageStateFor(currentView);
  if (!st) return;
  if (st.sort === key) st.dir = st.dir === 'desc' ? 'asc' : 'desc'; else { st.sort = key; st.dir = 'asc'; }
  st.page = 1;
  rerenderTable();
}
function reloadCurrent() { loadView(currentView).catch(e => { if (e.message !== 'unauthorized') toast(e.message, 'err'); }); }

function handleClick(e) {
  // 账号详情 Tab 切换
  const acctab = e.target.closest('[data-acctab]');
  if (acctab) { switchAccTab(acctab.dataset.acctab); return; }
  // 添加账号弹窗的 tab 切换
  const addTab = e.target.closest('[data-add-tab]');
  if (addTab) { window.__addTab = { tab: addTab.dataset.addTab }; if (window.__addRender) window.__addRender(); return; }
  // 通用分页 / 排序（客户端表格）
  const sbtn = e.target.closest('[data-tsort]');
  if (sbtn) {
    if (currentView === 'invite') { const st = qs('invite', {}); if (st.sort === sbtn.dataset.tsort) st.dir = st.dir === 'desc' ? 'asc' : 'desc'; else { st.sort = sbtn.dataset.tsort; st.dir = 'asc'; } st.page = 1; filterInviteTable(); return; }
    onTableSort(sbtn.dataset.tsort); return;
  }
  const pbtn = e.target.closest('[data-tpage]');
  if (pbtn && pbtn.dataset.tpage) {
    const st = pageStateFor(currentView);
    if (st) { st.page = Math.max(1, parseInt(pbtn.dataset.tpage, 10) || 1); }
    rerenderTable();
    return;
  }
  // 请求记录表头排序
  const rq = e.target.closest('[data-rqsort]');
  if (rq) { const st = QS.requests; if (st.sort === rq.dataset.rqsort) st.dir = st.dir === 'desc' ? 'asc' : 'desc'; else { st.sort = rq.dataset.rqsort; st.dir = 'desc'; } st.page = 1; const vr = document.querySelector('#viewRoot'); if (vr && vr._reqRefresh) vr._reqRefresh(); else reloadCurrent(); return; }
  // 导航
  const nav = e.target.closest('.nav a[data-v]');
  if (nav) { switchView(nav.dataset.v); return; }
  const go = e.target.closest('[data-go]');
  if (go) { switchView(go.dataset.go); return; }
  // 覆盖层关闭
  if (e.target.matches('[data-ovl]') || e.target.closest('[data-ovl-close]')) { closeDrawer(); return; }
  // 确认弹窗（按钮必须先于 backdrop 判断）
  const cm = e.target.closest('[data-cm]');
  if (cm) {
    const root = $('overlayRoot');
    const v = cm.dataset.cm === '1';
    const fn = root._cm; root._cm = null;
    if (v || !root._prev) { root.innerHTML = ''; } else { root.innerHTML = root._prev; } // 取消时恢复原弹窗
    root._prev = '';
    if (fn) fn(v);
    return;
  }
  const cp = e.target.closest('[data-cp]');
  if (cp) {
    const root = $('overlayRoot');
    const inp = $('cPrompt'); const v = cp.dataset.cp === '1' ? (inp ? inp.value : '') : null;
    const fn = root._cp; root._cp = null;
    if (v === null || !root._prev) { root.innerHTML = ''; }
    root._prev = '';
    if (fn) fn(v);
    return;
  }
  // 点确认框背景 = 取消
  if (e.target.matches('[data-cmodal]')) { const r = $('overlayRoot'); const fn = r._cm || r._cp; r._cm = null; r._cp = null; r.innerHTML = r._prev || ''; r._prev = ''; if (fn) fn(false); return; }
  // 表格行点击（账号行）
  const row = e.target.closest('tr[data-trow]');
  if (row && !e.target.closest('button, a, input, select')) {
    if (currentView === 'accounts' || currentView === 'overview') openAccount(row.dataset.trow);
    else if (currentView === 'balance') openBalanceDetail(row.dataset.trow);
    else if (currentView === 'billing') openBillDetail(row.dataset.trow);
    else if (currentView === 'invite') openInviteDetail(row.dataset.trow);
    return;
  }
  // 按钮动作
  const btn = e.target.closest('[data-act]');
  if (!btn) return;
  const act = btn.dataset.act, uid = btn.dataset.uid;
  dispatchAct(act, btn, uid).catch(err => { if (err.message !== 'unauthorized') toast(err.message || String(err), 'err'); });
}

// rerenderTable 通用「翻页 / 改每页条数 / 排序后」的视图重绘：本地有过滤回调的直接重绘，
// 其余走 reloadCurrent()。各视图的交互动作统一走这里，避免漏视图。
function rerenderTable() {
  const vr = document.querySelector('#viewRoot');
  if (currentView === 'overview' && vr && vr._ovRedraw) { vr._ovRedraw(); return; }
  if (currentView === 'accounts' && vr && vr._accFilter) { vr._accFilter(); return; }
  if (currentView === 'balance' && vr && vr._balFilter) { vr._balFilter(); return; }
  if (currentView === 'billing' && vr && vr._billDraw) { vr._billDraw(); return; }
  if (currentView === 'invite') { filterInviteTable(); return; }
  if (currentView === 'requests' && vr && vr._reqRefresh) { vr._reqRefresh(); return; }
  if (currentView === 'models') { filterModelTable(); return; }
  if (currentView === 'logs' && vr && vr._logDraw) { vr._logDraw(); return; }
  if (currentView === 'usage' && vr && vr._usgDraw) { vr._usgDraw(); return; }
  reloadCurrent();
}

function setPagerSize(size) {
  const st = pageStateFor(currentView);
  if (!st) return;
  st.size = size; st.page = 1;
  rerenderTable();
}

async function dispatchAct(act, btn, uid) {
  if (act === 'batch-hide') { batchHide(); return; }
  if (act === 'ov-reload') { reloadCurrent(); return; }
  if (act === 'selftest-run') { await runSelfTest(uid, btn); return; }
  if (act === 'inv-reload') { if (currentView === 'invite') { toast('正在刷新邀请/签到数据…', ''); const ok = await loadInviteOverview(qs('invite', { q: '', page: 1, size: 20, sort: 'token_balance', dir: 'desc' }), true); if (ok) toast('邀请/签到数据已刷新', 'ok'); } return; }
  if (act === 'inv-batch') { await runInviteBatch(btn && btn.dataset.op); return; }
  if (act === 'inv-open') { openInviteDetail(uid); return; }
  if (act === 'inv-claim-one' || act === 'chk-claim-all') {
    try {
      const w = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin');
      const tasks = ((w.dailyTasks && w.dailyTasks.tasks) || []).filter(t => t.completed && !t.rewarded);
      if (!tasks.length) { toast('暂无可领取任务', ''); } else {
        let n = 0, add = 0;
        batchShow('领取任务（' + uid + '）', tasks.length);
        for (let i = 0; i < tasks.length; i++) {
          const t = tasks[i];
          batchUpdate({ label: '领取任务（' + uid + '）', total: tasks.length, done: i, ok: n, failed: i - n, finished: false });
          try { await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin/task/claim?taskKey=' + encodeURIComponent(t.taskKey), { method: 'POST', body: '{}' }); n++; add += t.rewardTokens || 0; } catch (e) {}
        }
        batchUpdate({ label: '领取任务（' + uid + '）', total: tasks.length, done: tasks.length, ok: n, failed: tasks.length - n, finished: true });
        toast(n ? ('已领取 ' + n + ' 个任务，+' + fmtNum(add) + ' Tokens') : '领取失败', n ? 'ok' : 'err');
      }
    } catch (e) { toast(e.message || '领取失败', 'err'); }
    await refreshInviteAfterAction(uid); return;
  }
  if (act === 'chk-do') {
    try { await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin/do', { method: 'POST', body: '{}' }); toast('签到成功', 'ok'); } catch (e) { toast(e.message || '签到失败', 'err'); }
    await refreshInviteAfterAction(uid); return;
  }
  if (act === 'chk-claim') {
    const key = btn && btn.dataset.key;
    try { await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin/task/claim?taskKey=' + encodeURIComponent(key), { method: 'POST', body: '{}' }); toast('奖励已领取', 'ok'); } catch (e) { toast(e.message || '领取失败', 'err'); }
    await refreshInviteAfterAction(uid); return;
  }
  if (act === 'reward-exchange') { openExchangeModal(uid); return; }
  if (act === 'reward-exchange-go') { await doRewardExchange(uid); return; }
  if (act === 'chk-withdraw') {
    if (!(await confirmModal('提现 Token', '把可提现 Token 兑换到账号余额，确认继续？', '提现', false))) return;
    try { await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/checkin/withdraw', { method: 'POST', body: '{}' }); toast('提现成功', 'ok'); } catch (e) { toast(e.message || '提现失败', 'err'); }
    await refreshInviteAfterAction(uid); return;
  }
  if (act === 'inv-copy') { if (await copyText(btn.dataset.val || '')) toast('已复制到剪贴板', 'ok'); else toast('复制失败，请手动选择', 'err'); return; }
  // 账号/Key 动作
  if (act.startsWith('acc-') || act.startsWith('key-') || act.startsWith('keys-') || act.startsWith('reauth-') || act.startsWith('pwd-')) {
    if (act === 'acc-open') { openAccount(uid); return; }
    if (act === 'acc-invite') { overlayDirty = false; closeOverlay(); drawerUid = null; openInviteDetail(uid); return; }
    if (act === 'acc-new') { openAddAccount(); return; }
    if (act === 'acc-clear-filters') { const r = document.querySelector('#viewRoot'); if (r && r._accClear) r._accClear(); return; }
    if (act === 'acc-reload') { reloadCurrent(); return; }
    if (act === 'acc-refresh-all') {
      const pv = await runBatchTask('/panel/api/balance', '{}', '刷新全部余额');
      if (!pv) return;
      toast('刷新完成：成功 ' + (pv.ok ?? 0) + ' / 失败 ' + (pv.failed ?? 0), (pv.failed ? 'err' : 'ok'));
      reloadCurrent(); return;
    }
    if (act === 'acc-verify-all') {
      const pv = await runBatchTask('/panel/api/accounts/verify-all', '{}', '批量账号验活');
      if (!pv) return;
      const auto = (pv.results || []).filter(x => (x.message || '').includes('已自动禁用')).length;
      toast('验活完成：存活 ' + (pv.ok ?? 0) + ' / 失败 ' + (pv.failed ?? 0) + (pv.skipped ? ' / 跳过 ' + pv.skipped : '') + (auto ? '（自动禁用 ' + auto + ' 个）' : ''), (pv.failed ? 'warn' : 'ok'));
      reloadCurrent(); return;
    }
    if (act === 'acc-verify') {
      if (btn) btn.disabled = true;
      try {
        const r = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/verify', { method: 'POST', body: '{}' });
        if (r.ok) toast('验活通过：账号正常响应', 'ok');
        else toast('验活失败：' + (r.message || '未知错误') + (r.disabled ? '（已自动禁用）' : ''), 'err');
        await refreshDrawer(uid);
        reloadCurrent();
      } catch (e) { toast('验活失败：' + (e.message || e), 'err'); }
      finally { if (btn) btn.disabled = false; }
      return;
    }
    if (act === 'reauth-options') { openReauthModal(uid, '需要二次验证'); return; }
    if (act === 'reauth-verify') { await reauthVerify(uid); return; }
    await accountAction(act, uid, btn); return;
  }
  if (act.startsWith('add-')) { await addAccountAction(act); return; }
  if (act === 'mod-probe') {
    const pv = await runBatchTask('/panel/api/models/probe', '{}', '实测账号模型');
    if (!pv) return;
    toast('完成：成功 ' + (pv.ok ?? 0) + ' / 失败 ' + (pv.failed ?? 0), (pv.failed ? 'warn' : 'ok'));
    reloadCurrent(); return;
  }
  if (act === 'mod-clear-filters') { QS.models = { page: 1, size: QS.models ? QS.models.size || 20 : 20, sort: 'context_length', dir: 'desc', q: '', fn: '', ctx: 'all', mm: 'all', avail: 'all' }; reloadCurrent(); return; }
  if (act === 'inv-clear-filters') { const st = qs('invite', {}); st.q = ''; st.page = 1; const q = document.querySelector('#viewRoot [data-inv-q]'); if (q) q.value = ''; filterInviteTable(); return; }
  if (act === 'bill-clear-filters') { QS.billing.q = ''; QS.billing.page = 1; reloadCurrent(); return; }
  if (act === 'bal-clear-filters') { QS.balance.q = ''; QS.balance.bal = 'all'; QS.balance.scope = 'all'; QS.balance.page = 1; reloadCurrent(); return; }
  if (act === 'usg-clear-filters') { QS.usage.q = ''; QS.usage.page = 1; reloadCurrent(); return; }
  if (act === 'log-clear-filters') { QS.logs.ch = ''; QS.logs.q = ''; QS.logs.page = 1; reloadCurrent(); return; }
  if (act === 'req-clear') { QS.requests = { page: 1, size: QS.requests.size || 20, sort: 'time', dir: 'desc', q: '', account: '', model: '', outcome: '', retried: '', channel: '', from: '', to: '', range: 'all' }; reloadCurrent(); return; }
  if (act === 'req-detail') { showReqDetail(btn.dataset.exp); return; }
  if (act === 'bill-open') { openBillDetail(uid); return; }
  if (act === 'bill-reload') {
    const vr = document.querySelector('#viewRoot');
    if (vr && vr._billRefresh) { await vr._billRefresh(); return; }
    reloadCurrent(); return;
  }
  if (act === 'bal-open') { openBalanceDetail(uid); return; }
  if (act === 'bal-threshold-set') {
    const inp = $('balThrInput');
    const n = Number(inp && inp.value);
    if (inp && inp.value !== '' && (isNaN(n) || n < 0)) { toast('请输入有效金额', 'err'); return; }
    await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/threshold', { method: 'POST', body: JSON.stringify({ threshold: n || 0 }) });
    toast('阈值已更新', 'ok');
    drawBalanceDetail(uid);
    return;
  }
  if (act === 'bal-flow-reload') { await loadBalanceDetails(uid, 'balFlowBox', 20); return; }
  if (act === 'bal-reload') {
    const vr = document.querySelector('#viewRoot');
    if (vr && vr._balRefresh) { await vr._balRefresh(true); return; }
    reloadCurrent(); return;
  }
  if (act === 'bal-refresh') {
    const pv = await runBatchTask('/panel/api/balance', '{}', '刷新全部余额');
    if (!pv) return;
    toast('刷新完成：成功 ' + (pv.ok ?? 0) + ' / 失败 ' + (pv.failed ?? 0), (pv.failed ? 'err' : 'ok'));
    const vr = document.querySelector('#viewRoot');
    if (vr && vr._balRefresh) { await vr._balRefresh(false); return; }
    reloadCurrent(); return;
  }
  if (act === 'bal-threshold') {
    const cur = btn.dataset.cur || '0';
    const v = await promptModal('设置余额提醒阈值', '输入当余额低于此值时提醒的金额（CNY）', '例如 1', cur);
    if (v === null) return;
    const n = Number(v); if (isNaN(n) || n < 0) { toast('请输入有效金额', 'err'); return; }
    await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/threshold', { method: 'POST', body: JSON.stringify({ threshold: n }) });
    toast('阈值已更新', 'ok'); reloadCurrent(); return;
  }
  if (act === 'log-reload') { reloadCurrent(); return; }
  if (act === 'cfg-save') { await saveConfigUI(); return; }
  if (act === 'cfg-reload') { await viewConfig(document.querySelector('#viewRoot')); toast('已重新加载', ''); return; }
  if (act === 'cfg-reset') { cfgData = JSON.parse(cfgOriginal); await viewConfig(document.querySelector('#viewRoot')); toast('已恢复为磁盘上的已保存配置', ''); return; }
  if (act === 'cfg-defaults') { resetGroupDefaults(btn.dataset.grp); return; }
  if (act === 'cfg-apply-json') { applyCfgJson(); return; }
  if (act === 'cfg-copy-secret') { const p = btn.dataset.path; const v = getPath(cfgData, p) || ''; if (await copyText(v)) toast('已复制到剪贴板', 'ok'); else toast('复制失败，请手动选择', 'err'); return; }
}

/* ── 输入 / 选择事件委托 ──────────────────────────────── */
const debounceTimers = new Map();
// 按 key 独立去抖（每处调用点一个固定 key 对应一个 timer）：
// 跨视图 / 跨输入互不取消，同一输入连续敲字节流只保留最后一次。
function debounce(key, fn, ms) {
  if (debounceTimers.has(key)) clearTimeout(debounceTimers.get(key));
  debounceTimers.set(key, setTimeout(() => { debounceTimers.delete(key); fn(); }, ms || 250));
}

function handleInput(e) {
  const t = e.target;
  const v = currentView;
  if (v === 'overview') {
    if (t.matches('[data-ov-q]')) { const st = QS.overview; st.q = t.value; st.page = 1; debounce('ov-filter', () => { const r = document.querySelector('#viewRoot'); if (r && r._ovRedraw) r._ovRedraw(); }); return; }
    return;
  }
  if (v === 'accounts') {
    if (t.matches('[data-acc-q]')) { const st = QS.accounts; st.q = t.value; st.page = 1; debounce('acc-filter', () => { const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); }); return; }
    return;
  }
}

function handleChange(e) {
  const t = e.target;
  const v = currentView;
  if (v === 'overview' && t.matches('[data-ov-state]')) { const st = QS.overview; st.state = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._ovRedraw) r._ovRedraw(); return; }
  if (t.matches('[data-tpsize]')) { setPagerSize(parseInt(t.value, 10) || 20); return; }
  if (t.matches('[data-tsize]')) { setPagerSize(parseInt(t.value, 10) || 20); return; }
  if (v === 'accounts' && t.matches('[data-acc-state]')) { const st = QS.accounts; st.state = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
  if (v === 'accounts' && t.matches('[data-acc-token]')) { const st = QS.accounts; st.token = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
  if (v === 'accounts' && t.matches('[data-acc-bal]')) { const st = QS.accounts; st.bal = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
  if (v === 'accounts' && t.matches('[data-acc-used]')) { const st = QS.accounts; st.used = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
  if (v === 'accounts' && t.matches('[data-acc-act]')) { const st = QS.accounts; st.act = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
  if (v === 'accounts' && t.matches('[data-acc-pwd]')) { const st = QS.accounts; st.pwd = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
  // 账号自检：切换类型 / 模型
  if (t.matches('[data-st-kind]')) {
    const st = (window.__selfTest = window.__selfTest || { kind: 'text', model: '' });
    st.kind = t.value;
    const opts = selfTestModels(st.kind);
    const defs = selfTestDefaults();
    st.model = opts.includes(defs[st.kind]) ? defs[st.kind] : (opts[0] || '');
    const a = (lastOverview && lastOverview.accounts || []).find(x => x.uid === drawerUid) || { uid: drawerUid, key_state: 'ready' };
    const box = $('selfTestBox');
    if (box) box.innerHTML = selfTestHTML(a);
    return;
  }
  if (t.matches('[data-st-model]')) {
    const st = (window.__selfTest = window.__selfTest || { kind: 'text', model: '' });
    st.model = t.value; return;
  }
}

function filterModelTable() {
  const st = QS.models; const kw = st.q.trim().toLowerCase();
  const rows = modelRows(st);
  const el = $('modTable'); if (el && el._cols) el.innerHTML = clientTable(rows, el._cols, st, kw, { empty: '没有匹配的模型' });
  // 更新工具栏里「共 N 个模型」计数。
  const box = $('viewRoot') && $('viewRoot').querySelector('.box');
  if (box) Array.from(box.querySelectorAll('.toolbar .hint')).forEach(h => {
    if (h.textContent.includes('个模型')) h.textContent = '共 ' + rows.length + ' 个模型';
  });
}
let __models = [];

/* ── 初始化 ───────────────────────────────────────────── */
function initEvents() {
  $('navList').addEventListener('click', handleClick);
  $('viewRoot').addEventListener('click', handleClick);
  $('viewRoot').addEventListener('input', handleInput);
  $('viewRoot').addEventListener('change', handleChange);
  $('overlayRoot').addEventListener('click', handleClick);
  $('overlayRoot').addEventListener('change', handleChange);
  $('overlayRoot').addEventListener('keydown', e => { const t = e.target; if (t.id === 'cPrompt' && e.key === 'Enter') { const cp = document.querySelector('[data-cp="1"]'); if (cp) cp.click(); } });
  document.addEventListener('keydown', e => { if (e.key === 'Escape') { const ov = document.querySelector('[data-ovl],[data-cmodal]'); if (ov) { if (ov.hasAttribute('data-ovl')) closeDrawer(); else closeOverlay(); } } });
  $('btnRefresh').addEventListener('click', () => reloadCurrent());
  $('btnLogout').addEventListener('click', () => { clearKey(); closeOverlay(); showGate(''); });
  $('btnTheme').addEventListener('click', cycleTheme);
  $('gateGo').addEventListener('click', tryGate);
  $('gateKey').addEventListener('keydown', e => { if (e.key === 'Enter') tryGate(); });
}

async function boot() {
  applyTheme();
  initEvents();
  if (!storedKey()) {
    try { await api('/panel/api/overview'); } catch (e) { return; }
  }
  try {
    await api('/panel/api/overview');
    hideGate();
    switchView('overview');
  } catch (e) {
    showGate('');
  }
}
window.addEventListener('DOMContentLoaded', boot);
