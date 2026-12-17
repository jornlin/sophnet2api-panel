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
  dash: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="3" width="7" height="9" rx="1.5"/><rect x="14" y="3" width="7" height="5" rx="1.5"/><rect x="14" y="12" width="7" height="9" rx="1.5"/><rect x="3" y="16" width="7" height="5" rx="1.5"/></svg>',
  user: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="8" r="4"/><path d="M4 21v-1a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v1"/></svg>',
  box: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 8l-9-5-9 5 9 5 9-5z"/><path d="M3 8v8l9 5 9-5V8"/><path d="M12 13v8"/></svg>',
  chart: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M3 3v18h18"/><path d="M7 15l4-5 3 3 4-6"/></svg>',
  pulse: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M3 12h4l2-7 4 14 2-7h6"/></svg>',
  list: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/></svg>',
  layers: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 2l10 5-10 5L2 7l10-5z"/><path d="M2 12l10 5 10-5"/><path d="M2 17l10 5 10-5"/></svg>',
  bill: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M6 2h12v20l-3-2-3 2-3-2-3 2V2z"/><path d="M9 7h6M9 11h6M9 15h4"/></svg>',
  sliders: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/></svg>',
  terminal: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 17l6-5-6-5"/><path d="M12 19h8"/></svg>',
  search: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/></svg>',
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
  cloud: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M18 10a5 5 0 0 0-9.7-1.5A4 4 0 0 0 6 16h11a3.5 3.5 0 0 0 1-6z"/></svg>',
  gear: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1-1.6 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.6-1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.6 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>',
  sun: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/></svg>',
  moon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z"/></svg>',
  empty: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M3 7l9-4 9 4v10l-9 4-9-4V7z"/><path d="M3 7l9 4 9-4M12 11v10"/></svg>',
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
function fmtTime(s) {
  if (!s) return '—';
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const p = n => String(n).padStart(2, '0');
  return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
}
function fmtTimeSec(s) {
  if (!s) return '—';
  const d = new Date(s);
  if (isNaN(d.getTime())) return s;
  const p = n => String(n).padStart(2, '0');
  return fmtTime(s) + ':' + p(d.getSeconds());
}
function fmtUptime(sec) {
  if (sec == null) return '—';
  const d = Math.floor(sec / 86400), h = Math.floor(sec % 86400 / 3600), m = Math.floor(sec % 3600 / 60), s = Math.floor(sec % 60);
  return (d ? d + 'd ' : '') + (h ? h + 'h ' : '') + (m ? m + 'm ' : '') + (s + 's');
}
function shortId(s) { s = String(s == null ? '' : s); return s.length > 18 ? s.slice(0, 8) + '…' + s.slice(-6) : (s || '—'); }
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
  let head = columns.map(c => {
    if (!c.sortable) return `<th class="${c.right ? 'right' : ''}">${esc(c.label)}</th>`;
    const on = st.sort === c.key;
    return `<th class="sortable ${on ? 'on ' + (st.dir || 'asc') : ''} ${c.right ? 'right' : ''}" data-tsort="${esc(c.key)}">${esc(c.label)}<span class="arr">▲</span></th>`;
  }).join('');
  let body = '';
  if (!paged.length) {
    body = `<tr><td colspan="${columns.length}"><div class="empty">${S().empty}<span>${esc(opts.empty || '暂无数据')}</span></div></td></tr>`;
  } else {
    body = paged.map(r => {
      const cls = opts.rowClick ? 'clickable' : '';
      const rid = opts.rowClick ? ` data-trow="${esc(opts.rowKey ? r[opts.rowKey] : '')}"` : '';
      return `<tr class="${cls}"${rid}>` + columns.map(c => `<td class="${c.mono ? 'mono' : ''} ${c.right ? 'right' : ''}">${c.render ? c.render(r) : hl(r[c.key] == null ? '' : r[c.key], kw)}</td>`).join('') + '</tr>';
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
  return `<div class="tbl-wrap"><table><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>${pager}`;
}

/* ── 弹层 ─────────────────────────────────────────────── */
function openDrawer(title, html, onMount) {
  const root = $('overlayRoot');
  root.innerHTML = `<div class="overlay" data-ovl><div class="drawer"><header><h3>${esc(title)}</h3><span style="flex:1"></span><button class="icon-btn" data-ovl-close aria-label="关闭">${S().x}</button></header><div class="dbody">${html}</div></div></div>`;
  if (onMount) onMount(root);
}
function closeOverlay() { $('overlayRoot').innerHTML = ''; }

let confirmResolve = null;
function confirmModal(title, msg, okText, danger) {
  return new Promise(resolve => {
    confirmResolve = resolve;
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
    root.innerHTML = `<div class="modal-wrap" data-cmodal><div class="modal"><h3>${esc(title)}</h3><p>${esc(msg)}</p><input id="cPrompt" type="text" placeholder="${esc(placeholder || '')}" value="${esc(value || '')}"><div class="acts"><button class="btn sec" data-cp="0">取消</button><button class="btn" data-cp="1">确定</button></div></div></div>`;
    root._cp = resolve;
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
    { v: 'services', t: '项目服务', icon: 'layers' },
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
let refreshTimer = null;

function renderNav() {
  $('navList').innerHTML = NAV.map(g => `<div class="grp">${esc(g.grp)}</div>` + g.items.map(i => `<a data-v="${i.v}" class="${i.v === currentView ? 'on' : ''}">${S()[i.icon]}<span>${esc(i.t)}</span></a>`).join('')).join('');
}
function switchView(v) {
  if (!VIEW_TITLES[v]) v = 'overview';
  currentView = v;
  closeOverlay(); drawerUid = null;
  if (refreshTimer) { clearInterval(refreshTimer); refreshTimer = null; }
  renderNav();
  $('vtitle').textContent = VIEW_TITLES[v];
  $('vmeta').textContent = '';
  loadView(v).catch(e => { if (e.message !== 'unauthorized') toast(e.message || String(e), 'err'); });
}
async function loadView(v) {
  const root = $('viewRoot');
  const fn = VIEWS[v];
  if (!fn) return;
  try {
    await fn(root);
  } catch (e) {
    if (e.message === 'unauthorized') return;
    root.innerHTML = `<div class="box"><div class="empty">${S().alert}<span>${esc(e.message || String(e))}</span></div></div>`;
  }
}

/* ── 视图：概览 ───────────────────────────────────────── */
async function viewOverview(root) {
  const [d, usage, reqs] = await Promise.all([
    api('/panel/api/overview'),
    api('/panel/api/usage?hours=24').catch(() => null),
    api('/panel/api/request_logs?limit=8').catch(() => null),
  ]);
  lastOverview = d;
  $('ver').textContent = d.version || 'dev';
  $('vmeta').textContent = '运行 ' + fmtUptime(d.uptime_sec);
  const st = d.stats || {};
  const accs = d.accounts || [];
  const ready = st.keys_ready != null ? st.keys_ready : accs.filter(a => a.key_state === 'ready').length;
  const totalBal = accs.reduce((s, a) => s + (a.balance ? +a.balance.currentBalance || 0 : 0), 0);
  const tot = (usage && usage.totals) || {};
  const m = (reqs && reqs.metrics) || {};
  $('sigDot').className = 'dot' + (d.health === 'ok' ? '' : (d.health === 'empty' ? ' warn' : ' bad'));
  $('sigText').textContent = d.health === 'ok' ? '运行正常' : (d.health === 'empty' ? '无账号' : d.health);

  const hours = (usage && usage.series || []).filter(p => p.scope === 'hour');
  const chartPts = hours.map(p => ({ t: p.t.slice(11), v: p.requests || 0 }));
  const sch = d.scheduler || {};
  const alerts = accs.filter(a => a.balance_alert);

  root.innerHTML = `
    <div class="stats">
      ${statCard('账号总数', st.accounts ?? 0, '', (st.accounts || 0) - (ready || 0) > 0 ? ((st.accounts - ready) + ' 个缺 Key') : '全部有可用 Key', 'user')}
      ${statCard('可用 Key', ready ?? 0, ready > 0 ? 'ok' : 'warn', ready === 0 ? '网关无法推理' : '可直接调用', 'key')}
      ${statCard('总余额', fmtMoney(totalBal), 'accent', '各账号余额之和', 'money')}
      ${statCard('禁用 / 冷却', (st.disabled ?? 0) + ' / ' + (st.cooling ?? 0), (st.disabled || st.cooling) ? 'warn' : '', '在途 ' + (st.in_flight ?? 0), 'shield')}
      ${statCard('近 24h 请求', fmtNum(tot.requests || 0), '', '错误 ' + (tot.errors || 0) + ' · 成功率 ' + (m.success_rate != null ? Math.round(m.success_rate * 100) + '%' : '—'), 'pulse')}
      ${statCard('近 24h Tokens', fmtNum(tot.total_tokens || 0), '', '入 ' + fmtNum(tot.prompt_tokens || 0) + ' / 出 ' + fmtNum(tot.completion_tokens || 0), 'chart')}
    </div>
    ${ready === 0 && accs.length > 0 ? `<div class="notice warn" style="margin-bottom:16px">${S().alert}<div>当前没有账号绑定网关用 API Key，推理请求会返回 <code>503 no_api_key</code>。到「账号与Key」页点击某个账号，创建 Key 或粘贴已有的完整 Key（<code>scak-…</code>）。</div></div>` : ''}
    ${alerts.length ? `<div class="notice warn" style="margin-bottom:16px">${S().alert}<div>余额预警：${alerts.map(a => `<b>${esc(a.nickname || a.uid)}</b>（可用 ${fmtMoney((a.balance ? a.balance.currentBalance - a.balance.creditLimit : 0))} ≤ 阈值 ${fmtMoney(a.balance ? a.balance.balanceThreshold : 0)}）`).join('、')}。到「余额看板」充值或调整阈值。</div></div>` : ''}
    ${sch.balance_interval_sec || sch.usage_interval_sec ? `<div class="row" style="margin-bottom:14px;gap:14px;font-size:12px;color:var(--ink-3)"><span>${S().clock} 调度器：</span>${sch.balance_interval_sec ? `余额每 ${Math.round(sch.balance_interval_sec / 60)} 分钟刷新（上次 ${esc(fmtTime(sch.last_balance_at))}，下次 ${esc(fmtTime(sch.balance_next))}）` : '余额刷新未开启'}${sch.usage_interval_sec ? ` · 用量每 ${Math.round(sch.usage_interval_sec / 60)} 分钟拉取` : ' · 用量拉取未开启'}</div>` : ''}
    <div class="grid-2">
      <div class="box">
        <header><h3>${S().chart}近 24 小时请求趋势</h3><span class="grow"></span><span class="hint">按小时</span></header>
        <div class="body">${barChart(chartPts, { height: 180, empty: '近 24 小时暂无请求' })}</div>
      </div>
      <div class="box">
        <header><h3>${S().clock}最近请求</h3><span class="grow"></span><button class="btn ghost sm" data-go="requests">查看全部</button></header>
        <div class="tbl-wrap">${(reqs && reqs.entries && reqs.entries.length) ? `<table><tbody>${reqs.entries.slice(0, 8).map(e => `<tr><td class="mono">${esc((e.time || '').slice(11, 19))}</td><td class="mono">${esc(e.model || '—')}</td><td><span class="tag ${e.ok ? 'ok' : 'bad'}">${e.status || e.outcome || '—'}</span></td><td class="mono right">${e.duration_ms != null ? e.duration_ms + 'ms' : '—'}</td></tr>`).join('')}</tbody></table>` : `<div class="empty">${S().empty}<span>暂无请求记录</span></div>`}</div>
      </div>
    </div>
    <div class="box">
      <header><h3>${S().user}账号状态</h3><span class="grow"></span><button class="btn sec sm" data-go="accounts">管理账号</button></header>
      <div class="tbl-wrap">${accs.length ? `<table><thead><tr><th>账号</th><th>网关 Key</th><th>状态</th><th class="right">余额</th><th class="right">累计 Token</th><th>操作</th></tr></thead><tbody>${accs.map(a => `<tr>
        <td><b>${esc(a.nickname || a.uid)}</b><div class="hint mono">${esc(a.uid)}${a.phone ? ' · ' + esc(a.phone) : ''}</div></td>
        <td>${a.key_state === 'ready' ? `<span class="tag ok"><span class="p"></span>就绪</span> <span class="mono hint">${esc(a.api_key_hint || '')}</span>` : `<span class="tag bad"><span class="p"></span>未绑定</span>`}</td>
        <td>${a.disabled ? '<span class="tag bad">禁用</span>' : a.cooling ? `<span class="tag warn">冷却 ${esc(a.reason || '')}</span>` : '<span class="tag ok">可用</span>'}</td>
        <td class="right mono">${a.balance ? fmtMoney(a.balance.currentBalance) : '—'}</td>
        <td class="right mono">${a.usage ? fmtNum(a.usage.total_tokens || 0) : '—'}</td>
        <td><button class="btn sec sm" data-act="acc-open" data-uid="${esc(a.uid)}">详情</button></td>
      </tr>`).join('')}</tbody></table>` : `<div class="empty">${S().user}<span>还没有账号，到「账号与Key」页添加</span></div>`}</div>
    </div>`;
}

/* ── 视图：账号与 API Key（融合） ─────────────────────── */
let lastOverview = null;

function acctStatusTag(a) {
  if (a.disabled) return '<span class="tag bad"><span class="p"></span>禁用</span>';
  if (a.cooling) return `<span class="tag warn"><span class="p"></span>冷却</span>`;
  if (a.balance_alert) return '<span class="tag warn"><span class="p"></span>余额预警</span>';
  return '<span class="tag ok"><span class="p"></span>可用</span>';
}
function tokenTag(a) {
  const t = a.token_state;
  if (t === 'ok') return '<span class="tag ok">有效</span>';
  if (t === 'expiring') return '<span class="tag warn">24h 内到期</span>';
  if (t === 'expired') return '<span class="tag bad">已过期</span>';
  return '<span class="tag">未知</span>';
}
function keyTag(a) {
  if (a.key_state === 'ready') return `<span class="tag ok"><span class="p"></span>已绑定</span> <span class="mono hint">${esc(a.api_key_hint || '')}</span>`;
  return '<span class="tag bad"><span class="p"></span>未绑定</span>';
}

async function viewAccounts(root) {
  const d = await api('/panel/api/overview');
  lastOverview = d;
  const st = qs('accounts', { page: 1, size: 20, sort: 'uid', dir: 'asc', q: '', state: 'all' });
  let rows = d.accounts || [];
  const all = rows.slice();
  // stats
  const ready = all.filter(a => a.key_state === 'ready').length;
  const tokExpired = all.filter(a => a.token_state === 'expired').length;
  const tokExpiring = all.filter(a => a.token_state === 'expiring').length;
  const alertCnt = all.filter(a => a.balance_alert).length;
  // filter
  const kw = (st.q || '').trim().toLowerCase();
  rows = rows.filter(a => {
    if (st.state === 'ready' && a.key_state !== 'ready') return false;
    if (st.state === 'missing' && a.key_state === 'ready') return false;
    if (st.state === 'disabled' && !a.disabled) return false;
    if (st.state === 'cooling' && !a.cooling) return false;
    if (st.state === 'enabled' && (a.disabled || a.cooling)) return false;
    if (st.state === 'alert' && !a.balance_alert) return false;
    if (kw) {
      const hay = [a.uid, a.nickname, a.phone, a.org_id, a.project_id, a.api_key_hint].join(' ').toLowerCase();
      if (!hay.includes(kw)) return false;
    }
    return true;
  });
  const cols = [
    { key: 'account', label: '账号', sortable: true, sortVal: a => (a.nickname || '') + a.uid, render: a => `<div><b>${hl(a.nickname || a.uid, kw)}</b></div><div class="hint mono">${hl(a.uid, kw)}${a.phone ? ' · ' + hl(a.phone, kw) : ''}</div>` },
    { key: 'key', label: '网关 Key', sortable: true, sortVal: a => a.key_state || '', render: a => keyTag(a) },
    { key: 'session', label: '会话', sortable: true, sortVal: a => a.token_state || '', render: a => tokenTag(a) },
    { key: 'status', label: '状态', sortable: true, sortVal: a => (a.disabled ? 2 : a.cooling ? 1 : 0), render: a => acctStatusTag(a) },
    { key: 'balance', label: '余额', sortable: true, right: true, mono: true, sortVal: a => a.balance ? +a.balance.currentBalance || 0 : -1, render: a => a.balance ? fmtMoney(a.balance.currentBalance) : '—' },
    { key: 'tokens', label: '累计 Token', sortable: true, right: true, mono: true, sortVal: a => a.usage ? a.usage.total_tokens || 0 : 0, render: a => a.usage ? fmtNum(a.usage.total_tokens || 0) : '—' },
    { key: 'ops', label: '操作', right: true, render: a => `<button class="btn sec sm" data-act="acc-open" data-uid="${esc(a.uid)}">管理</button>` },
  ];
  const stateOpts = [['all', '全部状态'], ['ready', 'Key 已绑定'], ['missing', '缺 Key'], ['enabled', '可用中'], ['cooling', '冷却中'], ['disabled', '已禁用'], ['alert', '余额预警']];
  root.innerHTML = `
    <div class="stats">
      ${statCard('账号', all.length, '', '共 ' + all.length + ' 个', 'user')}
      ${statCard('Key 已绑定', ready, ready === all.length && all.length ? 'ok' : (ready === 0 && all.length ? 'bad' : ''), '网关可调用', 'key')}
      ${statCard('缺 Key', all.length - ready, (all.length - ready) ? 'warn' : '', '需要绑定或创建', 'alert')}
      ${statCard('会话已过期', tokExpired, tokExpired ? 'bad' : '', (tokExpiring ? tokExpiring + ' 个 24h 内到期' : '无即将过期'), 'clock')}
      ${statCard('余额预警', alertCnt, alertCnt ? 'warn' : '', alertCnt ? '可用余额 ≤ 阈值' : '全部正常', 'money')}
    </div>
    <div class="box">
      <header>
        <h3>${S().user}账号与 API Key</h3>
        <span class="grow"></span>
        <button class="btn sm" data-act="acc-new">${S().plus}添加账号</button>
        <button class="btn sec sm" data-act="acc-refresh-all">${S().refresh}刷新全部余额</button>
      </header>
      <div class="toolbar">
        <div class="search w-lg"><input type="text" data-acc-q placeholder="搜索 uid / 昵称 / 手机 / 组织 / Key 尾号" value="${esc(st.q || '')}"></div>
        <select class="w-md" data-acc-state>${stateOpts.map(o => `<option value="${o[0]}" ${st.state === o[0] ? 'selected' : ''}>${o[1]}</option>`).join('')}</select>
        <span class="grow"></span>
        <span class="hint">点击行或「管理」查看详情：Key 绑定、二次验证、账单、服务</span>
      </div>
      <div id="accTable">${clientTable(rows, cols, st, kw, { empty: all.length ? '没有匹配的账号' : '还没有账号，点击「添加账号」登录或导入', rowClick: true, rowKey: 'uid' })}</div>
    </div>
    <div class="notice">${S().info}<div>说明：外层列表接口只返回<code>打码后的 Key</code>（如 <code>scak****zRfA</code>），拿不到完整明文；完整 Key 只在<strong>创建那一次</strong>返回。所以本面板在账号详情里提供两条闭环路径：①「创建新 Key」自动写入账号文件；②把官方控制台创建 Key 时保存的明文「粘贴绑定」进来，验证通过后立即写入。</div></div>`;

  function filterAccounts(list) {
    const k = (st.q || '').trim().toLowerCase();
    return list.filter(a => {
      if (st.state === 'ready' && a.key_state !== 'ready') return false;
      if (st.state === 'missing' && a.key_state === 'ready') return false;
      if (st.state === 'disabled' && !a.disabled) return false;
      if (st.state === 'cooling' && !a.cooling) return false;
      if (st.state === 'enabled' && (a.disabled || a.cooling)) return false;
      if (st.state === 'alert' && !a.balance_alert) return false;
      if (k) { const hay = [a.uid, a.nickname, a.phone, a.org_id, a.project_id, a.api_key_hint].join(' ').toLowerCase(); if (!hay.includes(k)) return false; }
      return true;
    });
  }
  root._accFilter = () => {
    const ti = root.querySelector('#accTable');
    if (ti) ti.innerHTML = clientTable(filterAccounts(all), cols, st, (st.q || '').toLowerCase(), { empty: '没有匹配的账号', rowClick: true, rowKey: 'uid' });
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
  openDrawer('账号详情 · ' + (a.nickname || a.uid), accountDrawerHTML(a));
  loadAccountKeys(uid);
  loadAccountBillingSum(uid);
  loadAccountMe(uid);
  loadBalanceDetails(uid);
}
/* 刷新详情抽屉：重拉 overview 后整体重绘，保留当前打开的弹层层级 */
async function refreshDrawer(uid) {
  if (!drawerUid || drawerUid !== uid) return;
  try {
    const d = await api('/panel/api/overview');
    lastOverview = d;
    const a = (d.accounts || []).find(x => x.uid === uid);
    if (!a) { closeOverlay(); drawerUid = null; return; }
    openDrawer('账号详情 · ' + (a.nickname || a.uid), accountDrawerHTML(a));
    loadAccountKeys(uid);
    loadAccountBillingSum(uid);
    loadAccountMe(uid);
    loadBalanceDetails(uid);
  } catch (e) { toast(e.message || String(e), 'err'); }
}

function accountDrawerHTML(a) {
  const base = '/panel/api/accounts/' + encodeURIComponent(a.uid);
  return `
    <div class="dhead" id="accHead">
      <div class="top">
        <div class="avatar">${esc((a.nickname || a.uid).slice(0, 1).toUpperCase())}</div>
        <div style="flex:1;min-width:0">
          <div class="nm">${esc(a.nickname || a.uid)}</div>
          <div class="sub">UID ${esc(a.uid)}${a.phone ? ' · ' + esc(a.phone) : ''}</div>
        </div>
        ${acctStatusTag(a)} ${keyTag(a)}
        <button class="btn sec sm" data-act="acc-bal" data-uid="${esc(a.uid)}">${S().refresh}刷新余额</button>
      </div>
      <div class="kv" style="margin-top:12px">
        <div class="k">组织 / 项目</div><div class="v mono">${esc(a.org_id || '—')} / ${esc(a.project_id || '—')}</div>
        <div class="k">会话</div><div class="v">${tokenTag(a)} <span class="hint mono">${a.expires ? '到期 ' + esc(fmtTime(a.expires)) : ''}</span></div>
        <div class="k">余额</div><div class="v mono">${a.balance ? `${fmtMoney(a.balance.currentBalance)}（充值 ${fmtMoney(a.balance.currentBalanceWithoutGift)} · 赠送 ${fmtMoney(a.balance.currentGiftBalance)} · 信控 ${fmtMoney(a.balance.creditLimit)} · 阈值 ${fmtMoney(a.balance.balanceThreshold)}）` : '—'}</div>
        <div class="k">累计用量</div><div class="v mono">${a.usage ? `${fmtNum(a.usage.requests)} 次 · ${fmtNum(a.usage.total_tokens)} tokens` : '—'}</div>
        <div class="k">创建时间</div><div class="v mono">${esc(fmtTime(a.created_at))}</div>
      </div>
      <div class="row" style="margin-top:12px">
        <button class="btn sec sm" data-act="acc-disable" data-uid="${esc(a.uid)}">${a.disabled ? '启用账号' : '禁用账号'}</button>
        ${a.cooling ? `<button class="btn sec sm" data-act="acc-clear" data-uid="${esc(a.uid)}">清除冷却</button>` : ''}
        <button class="btn sec sm" data-act="acc-refresh" data-uid="${esc(a.uid)}">续期会话</button>
        <button class="btn sec sm" data-act="acc-deactivate" data-uid="${esc(a.uid)}">注销</button>
        <button class="btn sec sm" data-act="acc-restore" data-uid="${esc(a.uid)}">恢复</button>
        <span style="flex:1"></span>
        <button class="btn danger sm" data-act="acc-remove" data-uid="${esc(a.uid)}">删除账号</button>
      </div>
    </div>

    <div class="dsec">
      <div class="t">${S().user}用户中心资料<span class="grow"></span></div>
      <div id="meBox"><div class="empty"><span class="spin"></span><span>加载中…</span></div></div>
    </div>

    <div class="dsec">
      <div class="t">${S().key}网关 API Key<span class="grow"></span></div>
      <div class="notice ${a.key_state === 'ready' ? 'ok' : 'warn'}">${a.key_state === 'ready' ? S().check : S().alert}<div>${a.key_state === 'ready'
        ? '网关已在用此账号的 Key：<code>' + esc(a.api_key_hint || '') + '</code>。完整 Key 只保存在服务器 <code>accounts/' + esc(a.uid) + '.json</code> 的 <code>api_key</code> 字段。'
        : '该账号还没有绑定可用 Key，推理请求会返回 503。可以点「创建新 Key」（可能需要二次验证），或把官方控制台保存的完整 Key 粘贴到下框绑定。'}</div></div>
      ${a.key_state === 'ready' ? `<div class="row" style="margin-top:10px">
        <span class="hint">完整 Key：</span>
        <input class="grow mono" id="fullKeyBox" type="password" readonly value="${esc(a.api_key_hint || '')}" style="max-width:420px">
        <button class="btn sec sm" data-act="key-reveal" data-uid="${esc(a.uid)}" data-shown="0">${S().key}查看</button>
        <button class="btn sec sm" data-act="key-copy" data-uid="${esc(a.uid)}">${S().copy}复制</button>
      </div>` : ''}
      <div class="row" style="margin-top:10px">
        <button class="btn sm" data-act="key-create" data-uid="${esc(a.uid)}">${S().plus}创建新 Key 并绑定</button>
        <button class="btn sec sm" data-act="key-test" data-uid="${esc(a.uid)}">测试连通性</button>
        <button class="btn ghost sm" data-act="key-clear" data-uid="${esc(a.uid)}" ${a.key_state === 'ready' ? '' : 'disabled'}>解除绑定</button>
      </div>
      <div class="row" style="margin-top:10px">
        <input class="grow mono" id="pasteKey" type="password" placeholder="粘贴完整 Key（scak-… 或官方创建的 Key），验证通过后写入账号文件" autocomplete="off">
        <button class="btn sec sm" data-act="key-paste" data-uid="${esc(a.uid)}">验证并绑定</button>
      </div>
      <div class="hint" style="margin-top:6px">提示：列表里显示 <code>scak****zRfA</code> 是上游打码后的值，<strong>不能</strong>用来粘贴或绑定；只接受创建时返回的完整明文。</div>
      <div id="reauthBox" style="margin-top:10px"></div>
    </div>

    <div class="dsec">
      <div class="t">${S().list}上游项目 Key 列表<span class="grow"></span><button class="btn ghost sm" data-act="keys-reload" data-uid="${esc(a.uid)}">${S().refresh}刷新</button></div>
      <div id="keysBox"><div class="empty"><span class="spin"></span><span>正在加载 Key 列表…</span></div></div>
    </div>

    <div class="dsec">
      <div class="t">${S().bill}本月费用概览<span class="grow"></span><button class="btn ghost sm" data-act="acc-billing-detail" data-uid="${esc(a.uid)}">查看月度账单</button></div>
      <div id="billSumBox" class="hint">加载中…</div>
    </div>

    <div class="dsec">
      <div class="t">${S().money}余额流水<span class="grow"></span><button class="btn ghost sm" data-act="bal-details" data-uid="${esc(a.uid)}">${S().refresh}刷新</button></div>
      <div id="balDetailsBox"><div class="empty"><span class="spin"></span><span>加载中…</span></div></div>
    </div>

    <details class="dsec">
      <summary class="hint" style="cursor:pointer;margin-bottom:8px">导出账号 JSON（含敏感凭证，慎用）</summary>
      <div class="row"><button class="btn sec sm" data-act="acc-json" data-uid="${esc(a.uid)}">显示/复制 JSON</button></div>
      <pre id="accJsonBox" hidden></pre>
    </details>`;
}

async function loadAccountKeys(uid) {
  const box = $('keysBox');
  if (!box) return;
  try {
    const d = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/keys');
    const ks = d.keys || [];
    if (!ks.length) { box.innerHTML = '<div class="empty">' + S().empty + '<span>该项目下暂无上游 API Key</span></div>'; return; }
    box.innerHTML = `<div class="tbl-wrap"><table><thead><tr><th>名称</th><th>Key（打码）</th><th>状态</th><th>创建时间</th><th>最近使用</th><th>网关</th></tr></thead><tbody>${ks.map(k => `<tr>
      <td><b>${esc(k.name || '—')}</b><div class="hint mono">#${esc(k.id || '')}</div></td>
      <td class="mono">${esc(k.apikey || '—')}</td>
      <td>${String(k.status || '').toUpperCase() === 'ENABLED' ? '<span class="tag ok">启用</span>' : `<span class="tag">${esc(k.status || '—')}</span>`}</td>
      <td class="mono hint">${esc(fmtTime(k.createdAt))}</td>
      <td class="mono hint">${k.lastUsedAt ? esc(fmtTime(k.lastUsedAt)) : '—'}</td>
      <td>${k.in_gateway ? '<span class="tag accent">正在使用</span>' : '<span class="hint">—</span>'}</td>
    </tr>`).join('')}</tbody></table></div>
    <div class="hint" style="margin-top:8px">共 ${ks.length} 把（项目 ${esc(d.project_id || '')}）。打码 Key 无法还原明文；显示「正在使用」的条目其打码值与本地已绑定 Key 一致。</div>`;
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
    box.innerHTML = `<div class="stats" style="margin-bottom:0">${statCard('本月费用', fmtMoney(b.currentMonthFee), 'accent', b.currentMonthDaysRange || '', 'money')}${statCard('预测月末', fmtMoney(b.estimateMonthFee), '', '', 'chart')}${statCard('项目数', (b.projects || []).length, '', '', 'layers')}</div>`;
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
      return `<tr><td class="mono hint">${esc(fmtTime(x.createdAt))}</td><td><span class="tag ${x.changeType === 'deduction' ? 'warn' : 'accent'}">${esc(label[x.changeType] || x.changeType || '—')}</span></td><td class="mono right" style="color:${neg ? 'var(--bad)' : 'var(--ok)'}">${neg ? '-' : '+'}${fmtMoney(amt).replace('¥', '¥')}</td><td class="mono right">${fmtMoney(x.currentBalance)}</td><td class="hint">${esc(x.des || '')}</td></tr>`;
    }).join('')}</tbody></table></div><div class="hint" style="margin-top:6px">共 ${d.total ?? list.length} 条${d.pages > 1 ? '，第 1 / ' + d.pages + ' 页' : ''}</div>`;
  } catch (e) { box.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div>`; }
}

/* 账号/Key 操作 */
async function accountAction(act, uid) {
  const base = '/panel/api/accounts/' + encodeURIComponent(uid);
  switch (act) {
    case 'acc-bal': {
      const r = await api(base + '/balance', { method: 'POST' });
      toast('余额：' + fmtMoney(r.balance && r.balance.currentBalance), 'ok');
      await refreshDrawer(uid);
      return;
    }
    case 'acc-refresh': await api(base + '/refresh', { method: 'POST' }); toast('会话已续期', 'ok'); break;
    case 'acc-disable': await api(base + '/disable', { method: 'POST' }); toast('已禁用', 'ok'); break;
    case 'acc-enable': await api(base + '/enable', { method: 'POST' }); toast('已启用', 'ok'); break;
    case 'acc-clear': await api(base + '/clear-cooldown', { method: 'POST' }); toast('已清除冷却', 'ok'); break;
    case 'acc-remove': {
      if (!(await confirmModal('删除账号', '确认删除账号 ' + uid + '？会同时删除 accounts/' + uid + '.json 文件，不可恢复。', '删除', true))) { await refreshDrawer(uid); return; }
      await api(base + '/remove', { method: 'POST' }); toast('已删除', 'ok'); drawerUid = null; closeOverlay(); reloadCurrent(); return;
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
      const r = await api(base + '/key', { method: 'POST' });
      if (r && r.sudu_required) { showReauth(uid, r.message); return; }
      if (r && r.api_key) {
        let copied = false;
        try { await navigator.clipboard.writeText(r.api_key); copied = true; } catch (e) {}
        toast(r.reused ? '已复用网关现有的可用 Key（未重复创建）' : (copied ? '新 Key 已创建并绑定，完整 Key 已复制到剪贴板' : '新 Key 已创建并绑定'), 'ok');
      }
      await refreshDrawer(uid);
      return;
    }
    case 'key-paste': {
      const inp = $('pasteKey'); const val = (inp && inp.value || '').trim();
      if (!val) { toast('请粘贴完整 Key', 'err'); return; }
      const r = await api(base + '/key', { method: 'PUT', body: JSON.stringify({ api_key: val }) });
      if (!r.ok) { toast(r.error || 'Key 验证未通过', 'err'); return; }
      toast('Key 验证通过并已绑定', 'ok');
      await refreshDrawer(uid);
      return;
    }
    case 'key-test': {
      const r = await api(base + '/key/test', { method: 'POST' });
      toast(r.ok ? 'Key 有效（HTTP ' + r.status + '）' : 'Key 无效：' + (r.status || '') + ' ' + (r.message || ''), r.ok ? 'ok' : 'err');
      return;
    }
    case 'key-reveal': {
      const box = $('fullKeyBox'); if (!box) return;
      const shown = btn.dataset.shown === '1';
      if (shown) { box.type = 'password'; box.value = btn.dataset.hint || ''; btn.dataset.shown = '0'; btn.textContent = '查看'; return; }
      const r = await api(base + '/key');
      if (!r.api_key) { toast('该账号没有绑定 Key', 'err'); return; }
      box.type = 'text'; box.value = r.api_key; btn.dataset.shown = '1'; btn.dataset.hint = r.api_key_hint || ''; btn.textContent = '隐藏';
      return;
    }
    case 'key-copy': {
      const r = await api(base + '/key');
      if (!r.api_key) { toast('该账号没有绑定 Key', 'err'); return; }
      try { await navigator.clipboard.writeText(r.api_key); toast('完整 Key 已复制到剪贴板', 'ok'); }
      catch (e) { toast('复制失败，请点「查看」后手动复制', 'err'); }
      return;
    }
    case 'key-clear': {
      if (!(await confirmModal('解除绑定', '只清除服务器里保存的 Key，不会删除上游的 Key。解除后该账号无法用于推理，确认继续？', '解除', true))) { await refreshDrawer(uid); return; }
      await api(base + '/key', { method: 'DELETE' }); toast('已解除绑定', 'ok');
      await refreshDrawer(uid);
      return;
    }
    case 'keys-reload': await loadAccountKeys(uid); return;
    case 'bal-details': await loadBalanceDetails(uid); return;
    case 'acc-billing-detail': QS.billing = Object.assign(qs('billing', {}), { uid }); closeOverlay(); drawerUid = null; switchView('billing'); return;
  }
  // 其余账号级动作：刷新抽屉 + 当前列表
  if (drawerUid === uid) await refreshDrawer(uid);
  else reloadCurrent();
}

function showReauth(uid, msg) {
  const box = $('reauthBox');
  if (!box) return;
  box.innerHTML = `<div class="notice warn">${S().shield}<div><b>需要二次验证</b>：${esc(msg || '')}<div class="row" style="margin-top:8px"><button class="btn sec sm" data-act="reauth-options" data-uid="${esc(uid)}">获取验证方式</button></div></div></div><div id="reauthForm" style="margin-top:8px"></div>`;
}
async function reauthOptions(uid) {
  const form = $('reauthForm');
  if (!form) return;
  form.innerHTML = '<div class="empty"><span class="spin"></span>查询验证方式…</div>';
  try {
    const opt = await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/reauth/options');
    const modes = [];
    if (opt.phoneAvailable !== false) modes.push({ method: 'OTP', channel: 'PHONE', label: '短信验证码', target: opt.maskedPhone || '' });
    if (opt.emailAvailable) modes.push({ method: 'OTP', channel: 'EMAIL', label: '邮箱验证码', target: opt.maskedEmail || '' });
    if (opt.passwordAvailable) modes.push({ method: 'PASSWORD', channel: '', label: '登录密码', target: '' });
    if (!modes.length) { form.innerHTML = `<div class="notice warn">${S().alert}<div>该账号没有可用的二次验证方式：${esc(JSON.stringify(opt))}</div></div>`; return; }
    const sel = modes.length > 1 ? `<select id="reauthMode" style="width:auto">${modes.map((m, i) => `<option value="${i}">${esc(m.label)}${m.target ? '（' + esc(m.target) + '）' : ''}</option>`).join('')}</select>` : '';
    form.innerHTML = `<div class="row">
      ${sel}
      <input style="width:160px" id="reauthCode" placeholder="${modes[0].method === 'PASSWORD' ? '登录密码' : '验证码'}" type="${modes[0].method === 'PASSWORD' ? 'password' : 'text'}" value="">
      <button class="btn sm" data-act="reauth-verify" data-uid="${esc(uid)}">提交验证</button>
      <span class="hint">${modes.length === 1 ? esc(modes[0].label + (modes[0].target ? ' · ' + modes[0].target : '')) : ''}</span>
    </div>
    <div class="hint" style="margin-top:6px">验证通过后，请再次点击「创建新 Key」。${modes.some(m => m.method === 'OTP') ? '验证码需先在官方客户端/网页触发发送。' : ''}</div>`;
    window.__reauthModes = modes;
    const msel = $('reauthMode'), inp = $('reauthCode');
    if (msel && inp) msel.addEventListener('change', () => {
      const m = modes[+msel.value] || modes[0];
      inp.type = m.method === 'PASSWORD' ? 'password' : 'text';
      inp.placeholder = m.method === 'PASSWORD' ? '登录密码' : '验证码';
      inp.value = '';
    });
  } catch (e) { form.innerHTML = `<div class="notice warn">${S().alert}<div>${esc(e.message)}</div></div>`; }
}
async function reauthVerify(uid) {
  const modes = window.__reauthModes || [{ method: 'OTP', channel: 'PHONE' }];
  const sel = $('reauthMode');
  const m = modes[sel ? +sel.value : 0] || modes[0];
  const val = ($('reauthCode') && $('reauthCode').value || '').trim();
  if (!val) { toast(m.method === 'PASSWORD' ? '请填登录密码' : '请填验证码', 'err'); return; }
  const body = m.method === 'PASSWORD' ? { method: 'PASSWORD', password: val } : { method: 'OTP', channel: m.channel, code: val };
  try {
    await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/reauth/verify', { method: 'POST', body: JSON.stringify(body) });
    toast('二次验证通过，请重新点击「创建新 Key」', 'ok');
    if ($('reauthBox')) $('reauthBox').innerHTML = '';
  } catch (e) { toast(e.message, 'err'); }
}

/* ── 添加账号弹层 ─────────────────────────────────────── */
function openAddAccount() {
  const html = `
    <div class="dsec">
      <div class="t">${S().cloud}短信验证码登录</div>
      <div class="notice warn">${S().info}<div>SophNet 发码需阿里云人机验证，请先在 <b>官方网页 / Sophteam 客户端</b> 用该手机号获取验证码，再回到这里填手机号 + 验证码完成登录并自动落盘。</div></div>
      <div class="row" style="margin-top:10px">
        <input class="grow" id="smsPhone" placeholder="手机号，如 13800000000" type="text">
        <input class="grow" id="smsCode" placeholder="6 位验证码" type="text">
        <input id="smsBiz" placeholder="business" value="0" style="width:90px" type="text">
        <button class="btn sm" data-act="add-sms">登录</button>
      </div>
    </div>
    <div class="dsec">
      <div class="t">${S().key}密码登录</div>
      <div class="row">
        <input class="grow" id="pwdAccount" placeholder="手机号或邮箱" type="text">
        <input class="grow" id="pwdPass" placeholder="密码" type="password">
        <button class="btn sec sm" data-act="add-pwd">登录</button>
      </div>
    </div>
    <div class="dsec">
      <div class="t">${S().list}导入账号 JSON</div>
      <textarea id="importJson" placeholder='粘贴账号 JSON（含 token / refreshToken / uid，可选 api_key）或 {"json":"..."}'></textarea>
      <div class="row" style="margin-top:8px">
        <button class="btn sm" data-act="add-import">导入并保存</button>
        <span class="hint">一个账号一个文件：<code>accounts/&lt;uid&gt;.json</code></span>
      </div>
    </div>
    <div class="dsec">
      <div class="t">${S().shield}设备授权</div>
      <div class="row"><button class="btn sec sm" data-act="add-device">开始设备授权</button><span class="hint" id="deviceHint"></span></div>
    </div>`;
  openDrawer('添加账号', html);
}
async function addAccountAction(act) {
  if (act === 'add-sms') {
    const phoneNumber = $('smsPhone').value.trim(), code = $('smsCode').value.trim();
    if (!phoneNumber || !code) { toast('请填手机号和验证码', 'err'); return; }
    const r = await api('/panel/api/login/code', { method: 'POST', body: JSON.stringify({ phoneNumber, code, business: ($('smsBiz') && $('smsBiz').value.trim()) || '0', client: '1' }) });
    toast('登录成功：' + (r.nickname || r.uid), 'ok'); closeOverlay(); await loadView(currentView);
  } else if (act === 'add-pwd') {
    const account = $('pwdAccount').value.trim(), password = $('pwdPass').value;
    if (!account || !password) { toast('请填账号和密码', 'err'); return; }
    const r = await api('/panel/api/login/password', { method: 'POST', body: JSON.stringify({ account, password, client: '1' }) });
    toast('登录成功：' + (r.nickname || r.uid), 'ok'); closeOverlay(); await loadView(currentView);
  } else if (act === 'add-import') {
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
function fnLabel(f) {
  if (!f) return '—';
  const map = { 'sophnet': '对话', 'aigc:IMAGE_GENERATOR': '生图', 'aigc:AUDIO_ASR': '语音识别', 'aigc:AUDIO_TTS': '语音合成', 'aigc:VIDEO_GENERATOR': '视频生成' };
  return map[f] || f;
}
async function viewModels(root) {
  const d = await api('/panel/api/models');
  const st = qs('models', { page: 1, size: 20, sort: 'id', dir: 'asc', q: '', fn: '' });
  const rows = d.models || [];
  __models = rows;
  const fns = Array.from(new Set(rows.map(m => m.function || '其他')));
  const fnSelected = st.fn;
  $('vmeta').textContent = rows.length + ' 个模型';
  const kw = (st.q || '').trim().toLowerCase();
  const list = rows.filter(m => {
    if (st.fn && (m.function || '其他') !== st.fn) return false;
    if (kw && ![m.id, m.name, m.upstream_key, m.function].join(' ').toLowerCase().includes(kw)) return false;
    return true;
  });
  const cols = [
    { key: 'id', label: 'ID', sortable: true, mono: true, render: m => `<b>${hl(m.id, kw)}</b><div class="hint mono">${esc(m.upstream_key || '')}</div>` },
    { key: 'name', label: '名称', sortable: true, render: m => hl(m.name || '', kw) },
    { key: 'function', label: '能力', sortable: true, render: m => `<span class="tag ${m.function === 'sophnet' ? 'accent' : 'cyan'}">${esc(fnLabel(m.function))}</span>${m.supports_image ? ' <span class="tag">图片</span>' : ''}${m.thinking && m.thinking !== 'disabled' ? ' <span class="tag warn">思考</span>' : ''}${m.credits ? ` <span class="tag">${esc(m.credits)}</span>` : ''}` },
    { key: 'context_length', label: '上下文', sortable: true, right: true, mono: true, render: m => fmtNum(m.context_length) },
    { key: 'max_output_tokens', label: '最大输出', sortable: true, right: true, mono: true, render: m => fmtNum(m.max_output_tokens) },
    { key: 'input_price', label: '价格 入/出（元/M）', sortable: true, right: true, mono: true, sortVal: m => m.input_price || 0, render: m => m.input_price != null ? `${esc(m.input_price)} / ${esc(m.output_price)}${m.input_cached_price ? ' <span class="hint">缓存 ' + esc(m.input_cached_price) + '</span>' : ''}` : '—' },
  ];
  root.innerHTML = `
    <div class="box">
      <header><h3>${S().box}模型目录</h3><span class="grow"></span><span class="hint">数据来自上游组织模型目录，10 分钟自动刷新</span></header>
      <div class="toolbar">
        <div class="search w-lg"><input type="text" data-mod-q placeholder="搜索模型 ID / 名称" value="${esc(st.q || '')}"></div>
        <select class="w-md" data-mod-fn><option value="">全部能力</option>${fns.map(f => `<option value="${esc(f)}" ${st.fn === f ? 'selected' : ''}>${esc(fnLabel(f))}</option>`).join('')}</select>
        <span class="grow"></span><span class="hint">共 ${rows.length} 个模型</span>
      </div>
      <div id="modTable">${clientTable(list, cols, st, kw, { empty: '没有匹配的模型' })}</div>
    </div>`;
  const mt = $('modTable');
  mt._cols = cols; mt._rows = () => list;
  const q = root.querySelector('[data-mod-q]');
  if (q) q.addEventListener('input', () => { st.q = q.value; st.page = 1; filterModelTable(); });
  const fnSel = root.querySelector('[data-mod-fn]');
  if (fnSel) fnSel.addEventListener('change', () => { st.fn = fnSel.value; st.page = 1; filterModelTable(); });
}

/* ── 视图：用量统计 ───────────────────────────────────── */
let lastUsage = null;
async function viewUsage(root) {
  const st = qs('usage', { page: 1, size: 10, sort: 'total_tokens', dir: 'desc', hours: 72, tab: 'account', q: '' });
  const d = await api('/panel/api/usage?hours=' + encodeURIComponent(st.hours));
  lastUsage = d;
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
    { key: 'avg_latency_ms', label: '平均延迟', sortable: true, right: true, mono: true, render: x => x.avg_latency_ms ? Math.round(x.avg_latency_ms) + ' ms' : '—' },
    { key: 'life', label: '累计(全历史)', right: true, mono: true, render: x => x.life ? fmtNum(x.life.total_tokens) : '—' },
    { key: 'last_ok', label: '最近成功', sortable: true, sortVal: x => x.last_ok || '', render: x => x.last_ok ? esc(fmtTime(x.last_ok)) : '—' },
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
  root.innerHTML = `
    <div class="toolbar" style="border:none;padding:0 0 12px">
      <select class="w-sm" data-usg-hours>${[[24, '近 24 小时'], [72, '近 3 天'], [168, '近 7 天'], [720, '近 30 天'], [0, '全部历史']].map(o => `<option value="${o[0]}" ${String(st.hours) === String(o[0]) ? 'selected' : ''}>${o[1]}</option>`).join('')}</select>
      <span class="hint">本地台账${d.since ? '（自 ' + esc(d.since) + '）' : ''} · 文件 ${fmtNum(d.file_bytes || 0)} B</span>
    </div>
    <div class="stats">
      ${statCard('请求', fmtNum(t.requests || 0), '', '错误 ' + fmtNum(t.errors || 0), 'pulse')}
      ${statCard('Prompt Tokens', fmtNum(t.prompt_tokens || 0), '', '', 'chart')}
      ${statCard('Completion Tokens', fmtNum(t.completion_tokens || 0), '', '', 'chart')}
      ${statCard('合计 Tokens', fmtNum(t.total_tokens || 0), 'accent', '', 'chart')}
      ${statCard('平均延迟', t.avg_latency_ms ? Math.round(t.avg_latency_ms) + ' ms' : '—', '', t.avg_tokens_per_second ? '吐字 ' + t.avg_tokens_per_second.toFixed(1) + ' t/s' : '', 'clock')}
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
      <div class="toolbar"><div class="search w-lg"><input type="text" data-usg-q placeholder="搜索${tab === 'account' ? '账号 / 昵称' : '模型'}名称" value="${esc(st.q || '')}"></div></div>
      <div id="usgTable"></div>
    </div>`;
  window.__usageCols = cols;
  const draw = () => {
    const kw2 = (st.q || '').trim().toLowerCase();
    let list = (tab === 'account' ? d.by_account || [] : d.by_model || []).slice();
    if (kw2) list = list.filter(x => (x.key + ' ' + (x.extra || '')).toLowerCase().includes(kw2));
    $('usgTable').innerHTML = clientTable(list, cols, st, kw2, { empty: '暂无用量记录（本地台账会在网关收到请求后记录）' });
  };
  draw();
  const q = root.querySelector('[data-usg-q]');
  if (q) q.addEventListener('input', () => { st.q = q.value; st.page = 1; draw(); });
  root.querySelectorAll('[data-usg-tab]').forEach(b => b.addEventListener('click', () => { st.tab = b.dataset.usgTab; st.page = 1; reloadCurrent(); }));
  const h = root.querySelector('[data-usg-hours]');
  if (h) h.addEventListener('change', () => { st.hours = h.value; st.page = 1; reloadCurrent(); });
}

/* ── 视图：请求记录（后端分页排序筛选） ───────────────── */
async function viewRequests(root) {
  const st = qs('requests', { page: 1, size: 20, sort: 'time', dir: 'desc', q: '', account: '', model: '', outcome: '', from: '', to: '', client_ip: '' });
  const params = new URLSearchParams();
  params.set('limit', st.size); params.set('page', st.page); params.set('sort', st.sort); params.set('order', st.dir);
  ['q', 'account', 'model', 'outcome', 'from', 'to', 'client_ip'].forEach(k => { if (st[k]) params.set(k, st[k]); });
  const d = await api('/panel/api/request_logs?' + params.toString());
  const es = d.entries || [];
  const m = d.metrics || {};
  const opts = await api('/panel/api/overview').catch(() => null);
  const accList = (opts && opts.accounts || []).map(a => a.uid);
  const modList = Array.from(new Set(es.map(e => e.model).filter(Boolean)));
  root.innerHTML = `
      <div class="stats" id="reqStats"></div>
      <div class="box">
        <div class="toolbar" id="reqToolbar">
          <div class="search w-lg"><input type="text" data-req="q" placeholder="搜索 request_id / 路径 / UA / IP / 模型…"></div>
          <input class="w-md" list="reqAccList" data-req="account" placeholder="账号 uid">
          <datalist id="reqAccList"></datalist>
          <input class="w-md" list="reqModList" data-req="model" placeholder="模型">
          <datalist id="reqModList"></datalist>
          <select class="w-sm" data-req="outcome"><option value="">全部结果</option><option value="success">成功</option><option value="http_error">HTTP 错误</option><option value="stream_error">流中断</option><option value="interrupted">被中断</option></select>
          <input class="w-md" type="datetime-local" data-req="from" title="开始时间">
          <input class="w-md" type="datetime-local" data-req="to" title="结束时间">
          <button class="btn sec sm" data-act="req-clear">清空筛选</button>
          <span class="grow"></span><span class="hint" id="reqMeta"></span>
        </div>
        <div id="reqTable"></div>
      </div>`;
  {
    const tb = $('reqToolbar');
    ['q', 'account', 'model', 'outcome', 'from', 'to'].forEach(k => { const el = tb.querySelector(`[data-req="${k}"]`); if (el) el.value = st[k] || ''; });
    tb.querySelectorAll('[data-req]').forEach(el => {
      const k = el.dataset.req;
      const handler = () => {
        st[k] = el.value; st.page = 1;
        if (k === 'q' || k === 'account' || k === 'model') debounce(() => reloadCurrent(), 350);
        else reloadCurrent();
      };
      el.addEventListener(k === 'q' || k === 'account' || k === 'model' ? 'input' : 'change', handler);
    });
  }
  $('reqStats').innerHTML = statCard('进程内请求', fmtNum(m.completed || 0), '', '成功 ' + fmtNum(m.succeeded || 0) + ' · 失败 ' + fmtNum(m.failed || 0) + '（自进程启动）', 'pulse') +
    statCard('成功率', m.success_rate != null && m.completed ? Math.round(m.success_rate * 100) + '%' : '—', m.success_rate >= 0.95 ? 'ok' : (m.completed && m.success_rate < 0.8 ? 'bad' : ''), 'HTTP ' + (m.http_success_rate != null && m.completed ? Math.round(m.http_success_rate * 100) + '%' : '—'), 'check') +
    statCard('平均耗时', m.avg_duration_ms ? Math.round(m.avg_duration_ms) + ' ms' : '—', '', '', 'clock') +
    statCard('在途', fmtNum(m.in_flight || 0), '', '', 'refresh') +
    statCard('归档', (m.archive && m.archive.enabled) ? fmtNum(m.archive.files || 0) + ' 文件' : '关闭', '', (m.archive && m.archive.enabled) ? fmtNum(m.archive.bytes || 0) + ' B' : '仅内存', 'box');
  const accDl = $('reqAccList'), modDl = $('reqModList');
  if (accDl) accDl.innerHTML = accList.map(a => `<option value="${esc(a)}">`).join('');
  if (modDl) modDl.innerHTML = modList.map(a => `<option value="${esc(a)}">`).join('');
  $('reqMeta').textContent = '共 ' + fmtNum(d.total != null ? d.total : es.length) + ' 条' + (d.archived ? '（归档 ' + d.limit + ' / 页）' : '（内存最近事件）');
  const ecols = [
    { key: 'time', label: '时间', sortable: true, render: e => `<span class="mono">${esc(fmtTimeSec(e.time))}</span>` },
    { key: 'path', label: '路径', sortable: true, mono: true, render: e => esc(e.path || '—') },
    { key: 'model', label: '模型', sortable: true, mono: true, render: e => hl(e.model || '—', st.q) },
    { key: 'account', label: '账号', sortable: true, hint: true, render: e => hl(e.account || '—', st.q) },
    { key: 'status', label: '状态码', sortable: true, right: true, mono: true, render: e => `<span class="tag ${e.ok ? 'ok' : 'bad'}">${e.status || '—'}</span>` },
    { key: 'outcome', label: '结果', render: e => `<span class="tag ${e.ok ? 'ok' : 'warn'}">${esc(e.outcome || '—')}</span>` },
    { key: 'duration', label: '耗时', sortable: true, right: true, mono: true, render: e => e.duration_ms != null ? e.duration_ms + ' ms' : '—' },
    { key: 'ttfb', label: 'TTFB', sortable: true, right: true, mono: true, render: e => e.ttfb_ms ? e.ttfb_ms + ' ms' : '—' },
    { key: 'total_tokens', label: 'Tokens 入/出', sortable: true, right: true, mono: true, render: e => e.prompt_tokens != null ? fmtNum(e.prompt_tokens) + ' / ' + fmtNum(e.completion_tokens || 0) : '—' },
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
  const rows = [
    ['请求 ID', e.request_id], ['时间', fmtTimeSec(e.time)], ['路径', e.path],
    ['账号', e.account], ['模型', e.model], ['HTTP 状态', e.status], ['结果', e.outcome],
    ['总耗时', e.duration_ms != null ? e.duration_ms + ' ms' : ''], ['TTFB', e.ttfb_ms ? e.ttfb_ms + ' ms' : ''],
    ['上游 TTFB', e.upstream_ttfb_ms ? e.upstream_ttfb_ms + ' ms' : ''], ['重试次数', e.attempts],
    ['Prompt Tokens', e.prompt_tokens], ['Completion Tokens', e.completion_tokens], ['Total Tokens', e.total_tokens],
    ['缓存命中', e.cache_hit_tokens], ['缓存未命中', e.cache_miss_tokens],
    ['费用', e.has_credit || e.credit ? fmtMoney(e.credit) : '—'],
    ['工具声明 / 调用', (e.tools_declared || 0) + ' / ' + (e.tool_calls || 0)],
    ['客户端 IP', e.client_ip], ['User-Agent', e.user_agent],
  ].filter(r => r[1] !== undefined && r[1] !== null && r[1] !== '');
  openDrawer('请求详情', `<div class="kv">${rows.map(r => `<div class="k">${esc(r[0])}</div><div class="v mono">${esc(r[1])}</div>`).join('')}</div>`);
}

/* ── 视图：月度账单 ───────────────────────────────────── */
async function viewBilling(root) {
  const st = qs('billing', { page: 1, size: 10, sort: 'date', dir: 'desc', q: '' });
  const ov = await api('/panel/api/overview');
  const accs = ov.accounts || [];
  if (!accs.length) { root.innerHTML = `<div class="box"><div class="empty">${S().empty}<span>暂无账号</span></div></div>`; return; }
  if (!st.uid || !accs.some(a => a.uid === st.uid)) st.uid = accs[0].uid;
  const now = new Date();
  const ymEnd = now.getFullYear() + '-' + String(now.getMonth() + 1).padStart(2, '0') + '-' + String(now.getDate()).padStart(2, '0');
  if (!st.begin) st.begin = ymEnd.slice(0, 8) + '01';
  if (!st.end) st.end = ymEnd;
  root.innerHTML = `
      <div class="box"><header><h3>${S().bill}月度账单</h3><span class="grow"></span>
        <div class="row"><select id="billUid" style="width:200px"></select><input type="date" id="billBegin"><span class="hint">至</span><input type="date" id="billEnd"><button class="btn sm" data-act="bill-query">查询</button></div>
      </header><div id="billHead"></div></div>
      <div id="billBody"></div>`;
  const sel = $('billUid');
  sel.innerHTML = accs.map(a => `<option value="${esc(a.uid)}" ${a.uid === st.uid ? 'selected' : ''}>${esc(a.nickname || a.uid)}（${esc(a.uid)}）</option>`).join('');
  $('billBegin').value = st.begin; $('billEnd').value = st.end;
  sel.addEventListener('change', () => { st.uid = sel.value; st.page = 1; reloadCurrent(); });
  $('billBegin').addEventListener('change', () => { st.begin = $('billBegin').value; st.page = 1; reloadCurrent(); });
  $('billEnd').addEventListener('change', () => { st.end = $('billEnd').value; st.page = 1; reloadCurrent(); });
  try {
    const d = await api('/panel/api/accounts/' + encodeURIComponent(st.uid) + '/billing?begin=' + encodeURIComponent(st.begin) + '&end=' + encodeURIComponent(st.end));
    const b = d.billing || {};
    const dates = b.dates || [];
    const cost = (b.totalCost || []).map((v, i) => ({ t: dates[i] || String(i), v: v || 0 }));
    const tok = (b.totalToken || []).map((v, i) => ({ t: dates[i] || String(i), v: v || 0 }));
    const projs = d.projects || [];
    let bm = null;
    try { bm = await api('/panel/api/accounts/' + encodeURIComponent(st.uid) + '/billing_month'); } catch (e) {}
    const monthPts = bm ? (bm.months || []).map((mo, i) => ({ t: mo, v: (bm.total_cost || [])[i] || 0 })) : [];
    $('billHead').innerHTML = `<div class="body"><div class="stats" style="margin-bottom:12px">${statCard('区间费用', fmtMoney(b.currentMonthFee), 'accent', b.currentMonthDaysRange || (st.begin + ' ~ ' + st.end), 'money')}${statCard('预测月末', fmtMoney(b.estimateMonthFee), '', '', 'chart')}${statCard('累计 Token', fmtNum(tok.reduce((s, p) => s + p.v, 0)), '', '', 'pulse')}${statCard('项目数', projs.length, '', '', 'layers')}</div>
      <div class="grid-2">
        <div><div class="hint" style="margin-bottom:4px">每日费用（¥）</div>${barChart(cost, { height: 150, empty: '该区间无费用数据' })}</div>
        <div><div class="hint" style="margin-bottom:4px">每日 Tokens</div>${barChart(tok, { height: 150, empty: '该区间无 Token 数据' })}</div>
      </div></div>`;
    // 项目表 + 日期明细表
    const k = (st.q || '').trim().toLowerCase();
    let days = dates.map((dt, i) => ({ date: dt, cost: (b.totalCost || [])[i] || 0, tokens: (b.totalToken || [])[i] || 0 }));
    if (k) days = days.filter(x => x.date.includes(k));
    const dayCols = [
      { key: 'date', label: '日期', sortable: true, mono: true },
      { key: 'cost', label: '费用（¥）', sortable: true, right: true, mono: true, render: x => fmtMoney(x.cost) },
      { key: 'tokens', label: 'Tokens', sortable: true, right: true, mono: true, render: x => fmtNum(x.tokens) },
    ];
    $('billBody').innerHTML = `
      ${monthPts.length ? `<div class="box"><header><h3>${S().chart}近 12 个月费用趋势</h3><span class="grow"></span><span class="hint">月度费用（¥）</span></header><div class="body">${lineChart(monthPts, { height: 170, empty: '暂无月度数据' })}</div></div>` : ''}
      <div class="box"><header><h3>${S().layers}按项目汇总</h3></header><div class="tbl-wrap">${projs.length ? `<table><thead><tr><th>项目</th><th class="right">费用（¥）</th><th class="right">Tokens</th><th style="width:32%">占比</th></tr></thead><tbody>${projs.slice().sort((a, b2) => (b2.total_cost || 0) - (a.total_cost || 0)).map(p => { const max = Math.max(1, ...projs.map(x => x.total_cost || 0)); return `<tr><td><b>${esc(p.name)}</b><div class="hint mono">${esc(p.project_id)}</div></td><td class="mono right">${fmtMoney(p.total_cost)}</td><td class="mono right">${fmtNum(p.total_tokens)}</td><td><div class="hbar"><i style="width:${Math.max(2, Math.round((p.total_cost || 0) / max * 100))}%"></i></div></td></tr>`; }).join('')}</tbody></table>` : `<div class="empty">${S().empty}<span>无项目数据</span></div>`}</div></div>
      <div class="box"><header><h3>${S().clock}按日明细</h3><span class="grow"></span><div class="search w-md"><input type="text" data-bill-q placeholder="筛选日期，如 2026-12" value="${esc(st.q || '')}"></div></header><div id="billDays">${clientTable(days, dayCols, st, k, { empty: '无日明细' })}</div></div>`;
    const bq = root.querySelector('[data-bill-q]');
    const drawDays = () => { const k2 = (st.q || '').trim().toLowerCase(); const dd = days.filter(x => !k2 || x.date.includes(k2)); $('billDays').innerHTML = clientTable(dd, dayCols, st, k2, { empty: '无日明细' }); };
    $('billBody')._daysFilter = drawDays;
    if (bq) bq.addEventListener('input', () => { st.q = bq.value; st.page = 1; drawDays(); });
  } catch (e) {
    $('billHead').innerHTML = `<div class="body"><div class="notice warn">${S().alert}<div>${esc(e.message || String(e))}</div></div></div>`;
    $('billBody').innerHTML = '';
  }
}

/* ── 视图：余额看板 ───────────────────────────────────── */
async function viewBalance(root) {
  const st = qs('balance', { page: 1, size: 20, sort: 'currentBalance', dir: 'desc', q: '' });
  const [d, dash] = await Promise.all([api('/panel/api/balance'), api('/panel/api/dashboard').catch(() => null)]);
  const dashRows = (dash && dash.accounts) || [];
  const rows = d.accounts || [];
  const dashMap = {}; dashRows.forEach(r => { dashMap[r.uid] = r; });
  if (!st.uid || !rows.some(r => r.uid === st.uid)) st.uid = rows[0] && rows[0].uid;
  const st2 = dashMap[st.uid] && dashMap[st.uid].dashboard;
  const tot = rows.reduce((s, r) => s + (r.balance ? +r.balance.currentBalance || 0 : 0), 0);
  const gift = rows.reduce((s, r) => s + (r.balance ? +r.balance.currentGiftBalance || 0 : 0), 0);
  const debt = rows.reduce((s, r) => s + (r.balance ? +r.balance.currentDebt || 0 : 0), 0);
  const kw = (st.q || '').trim().toLowerCase();
  const list = rows.filter(r => !kw || [r.uid, r.balance && r.balance.creditLimitScope].join(' ').toLowerCase().includes(kw));
  const cols = [
    { key: 'uid', label: '账号 UID', sortable: true, mono: true, render: r => `<b>${hl(r.uid, kw)}</b>` },
    { key: 'currentBalance', label: '总余额', sortable: true, right: true, mono: true, sortVal: r => r.balance ? +r.balance.currentBalance || 0 : -1, render: r => r.balance ? `<b>${fmtMoney(r.balance.currentBalance)}</b>` : '—' },
    { key: 'currentBalanceWithoutGift', label: '充值余额', sortable: true, right: true, mono: true, sortVal: r => r.balance ? +r.balance.currentBalanceWithoutGift || 0 : -1, render: r => r.balance ? fmtMoney(r.balance.currentBalanceWithoutGift) : '—' },
    { key: 'currentGiftBalance', label: '赠送余额', sortable: true, right: true, mono: true, sortVal: r => r.balance ? +r.balance.currentGiftBalance || 0 : -1, render: r => r.balance ? fmtMoney(r.balance.currentGiftBalance) : '—' },
    { key: 'creditLimit', label: '信控额度', sortable: true, right: true, mono: true, sortVal: r => r.balance ? +r.balance.creditLimit || 0 : -1, render: r => r.balance ? fmtMoney(r.balance.creditLimit) : '—' },
    { key: 'currentDebt', label: '欠费', sortable: true, right: true, mono: true, sortVal: r => r.balance ? +r.balance.currentDebt || 0 : 0, render: r => (r.balance && r.balance.currentDebt) ? `<span class="tag bad">${fmtMoney(r.balance.currentDebt)}</span>` : '—' },
    { key: 'balanceThreshold', label: '提醒阈值', sortable: true, right: true, mono: true, render: r => r.balance ? fmtMoney(r.balance.balanceThreshold) : '—' },
    { key: 'ops', label: '操作', right: true, render: r => `<button class="btn sec sm" data-act="bal-threshold" data-uid="${esc(r.uid)}" data-cur="${r.balance ? r.balance.balanceThreshold : 0}">设阈值</button>` },
  ];
  root.innerHTML = `
    ${st2 ? `<div class="box"><header><h3>${S().chart}数据看板（${esc(st.uid)}）</h3><span class="grow"></span><select id="balDashUid" style="width:auto;font-size:12px">${rows.map(r => `<option value="${esc(r.uid)}" ${r.uid === st.uid ? 'selected' : ''}>${esc(r.uid)}</option>`).join('')}</select><span class="hint">账户侧 billing_board</span></header><div class="body"><div class="stats" style="margin-bottom:0">
      ${statCard('本月费用', fmtMoney(st2.curMonthFee), 'accent', '上月 ' + fmtMoney(st2.lastMonthFee), 'money')}
      ${statCard('今日费用', fmtMoney(st2.todayFee), '', '昨日 ' + fmtMoney(st2.yesterdayFee), 'chart')}
      ${statCard('预测月末', fmtMoney(st2.estimateMonthFee), '', '', 'chart')}
      ${statCard('本月 Tokens', fmtNum(st2.curMonthTokens), '', '上月 ' + fmtNum(st2.lastMonthTokens), 'pulse')}
      ${statCard('活跃 Key', st2.liveApiKeys ?? 0, '', '', 'key')}
    </div></div></div>` : ''}
    <div class="stats">
      ${statCard('账号总余额', fmtMoney(tot), 'accent', rows.length + ' 个账号', 'money')}
      ${statCard('赠送余额合计', fmtMoney(gift), '', '', 'chart')}
      ${statCard('欠费合计', fmtMoney(debt), debt > 0 ? 'bad' : '', '', 'alert')}
    </div>
    <div class="box">
      <header><h3>${S().money}组织余额</h3><span class="grow"></span><button class="btn sm" data-act="bal-refresh">${S().refresh}立即刷新全部</button></header>
      <div class="toolbar"><div class="search w-lg"><input type="text" data-bal-q placeholder="搜索账号 UID" value="${esc(st.q || '')}"></div></div>
      <div id="balTable">${clientTable(list, cols, st, kw, { empty: '暂无余额数据，点击「立即刷新全部」' })}</div>
    </div>
    <div class="box">
      <header><h3>${S().clock}余额流水（${esc(st.uid || '—')}）</h3><span class="grow"></span><button class="btn ghost sm" data-act="bal-flow-reload" data-uid="${esc(st.uid || '')}">${S().refresh}刷新</button></header>
      <div id="balFlowBox"></div>
    </div>`;
  if (st.uid) loadBalanceDetails(st.uid, 'balFlowBox', 20);
  const drawBal = () => { const k2 = (st.q || '').trim().toLowerCase(); $('balTable').innerHTML = clientTable(rows.filter(r => !k2 || String(r.uid).toLowerCase().includes(k2)), cols, st, k2, { empty: '无匹配账号' }); };
  root._balFilter = drawBal;
  const el = root.querySelector('[data-bal-q]');
  if (el) el.addEventListener('input', () => { st.q = el.value; st.page = 1; drawBal(); });
  const dsel = root.querySelector('#balDashUid');
  if (dsel) dsel.addEventListener('change', () => { st.uid = dsel.value; reloadCurrent(); });
}

/* ── 视图：项目服务 ───────────────────────────────────── */
async function viewServices(root) {
  const st = qs('services', { page: 1, size: 20, sort: 'uid', dir: 'asc', q: '' });
  root.innerHTML = `<div class="box"><header><h3>${S().layers}项目服务</h3><span class="grow"></span>
    <div class="search w-lg"><input type="text" data-svc-q placeholder="搜索 账号 / 资源 UUID / 服务名" value="${esc(st.q || '')}"></div>
    <button class="btn sec sm" data-act="svc-reload">${S().refresh}刷新</button></header>
    <div id="svcBox"><div class="empty"><span class="spin"></span><span>正在拉取各账号项目服务…</span></div></div></div>`;
  const sq = root.querySelector('[data-svc-q]');
  if (sq) sq.addEventListener('input', () => { st.q = sq.value; st.page = 1; debounce(() => loadServicesData(st), 300); });
  await loadServicesData(st);
}
async function loadServicesData(st) {
  const box = $('svcBox');
  if (!box) return;
  try {
    const d = await api('/panel/api/services' + (st.q ? '?q=' + encodeURIComponent(st.q) : ''));
    const accs = d.accounts || [];
    const items = [];
    accs.forEach(a => {
      if (a.error) { items.push({ uid: a.uid, uuid: '', name: '', err: a.error }); return; }
      (a.services || []).forEach(s => {
        const nm = s.displayServiceName || s.logicResourceName || '';
        items.push({ uid: a.uid, project: a.project_id || '', uuid: s.logicResourceUUID || s.id || '', name: nm || '（未命名服务）', named: !!nm, err: '' });
      });
    });
    const kw = (st.q || '').trim().toLowerCase();
    const total = items.reduce((s, x) => s + (x.err ? 0 : 1), 0);
    const cols = [
      { key: 'uid', label: '账号', sortable: true, mono: true, render: x => `<b>${hl(x.uid, kw)}</b>` },
      { key: 'project', label: '项目', sortable: true, mono: true, render: x => x.err ? '<span class="hint">—</span>' : hl(x.project, kw) },
      { key: 'name', label: '服务名', sortable: true, render: x => x.err ? `<span class="tag bad">${esc(x.err)}</span>` : (x.named ? hl(x.name, kw) : '<span class="hint">（未命名服务）</span>') },
      { key: 'uuid', label: '资源 UUID', sortable: true, mono: true, render: x => x.err ? '' : hl(x.uuid, kw) },
    ];
    box.innerHTML = `<div class="hint" style="padding:10px 16px">共 ${total} 项服务（${accs.length} 个账号）。上游对部分服务未返回名称，仅显示资源 UUID。</div>` + clientTable(items, cols, st, kw, { empty: '暂无服务数据' });
  } catch (e) {
    box.innerHTML = `<div class="notice warn" style="margin:12px 16px">${S().alert}<div>${esc(e.message || String(e))}</div></div>`;
  }
}

/* ── 视图：运行日志 ───────────────────────────────────── */
async function viewLogs(root) {
  const st = qs('logs', { page: 1, size: 50, sort: 'time', dir: 'desc', q: '', ch: '' });
  const d = await api('/panel/api/logs');
  root.innerHTML = `<div class="box"><header><h3>${S().terminal}运行日志</h3><span class="grow"></span><div class="search w-md"><input type="text" data-log-q placeholder="搜索日志内容" value="${esc(st.q || '')}"></div>
      <select class="w-sm" data-log-ch><option value="">全部频道</option><option value="sys">sys</option><option value="chat">chat</option><option value="task">task</option></select>
      <button class="btn sec sm" data-act="log-reload">${S().refresh}刷新</button></header><div id="logBody"></div></div>`;
  {
    const lq = root.querySelector('[data-log-q]');
    const lc = root.querySelector('[data-log-ch]');
    if (lc) lc.value = st.ch || '';
    if (lq) lq.addEventListener('input', () => { st.q = lq.value; st.page = 1; debounce(() => reloadCurrent(), 250); });
    if (lc) lc.addEventListener('change', () => { st.ch = lc.value; st.page = 1; reloadCurrent(); });
  }
  const kw = (st.q || '').trim().toLowerCase();
  let logs = (d.logs || []).map((l, i) => ({ i, ts: l.ts, ch: l.ch || 'sys', text: l.text || '' }));
  if (st.ch) logs = logs.filter(l => l.ch === st.ch);
  if (kw) logs = logs.filter(l => (l.text + ' ' + l.ch).toLowerCase().includes(kw));
  if (st.sort === 'time' && st.dir === 'asc') logs.reverse();
  const total = logs.length;
  const pages = Math.max(1, Math.ceil(total / st.size));
  if (st.page > pages) st.page = pages;
  const paged = logs.slice((st.page - 1) * st.size, st.page * st.size);
  const chCls = c => /err|fail|fatal|panic/i.test(c) ? 'err' : (/warn/i.test(c) ? 'warn' : '');
  $('logBody').innerHTML = paged.length ? `<div class="feed">${paged.map(l => `<div class="l"><span class="ts">${esc(fmtTimeSec(l.ts))}</span><span class="ch ${chCls(l.ch)}">${esc(l.ch)}</span><span class="tx">${hl(l.text, kw)}</span></div>`).join('')}</div>
    <div class="pager"><span>共 ${total} 条 · 第 ${st.page} / ${pages} 页</span><span class="grow"></span><select data-tpsize>${[25, 50, 100, 200].map(s => `<option value="${s}" ${s === st.size ? 'selected' : ''}>${s} 条/页</option>`).join('')}</select><button data-tpage="${st.page - 1}" ${st.page <= 1 ? 'disabled' : ''}>‹ 较新</button><button data-tpage="${st.page + 1}" ${st.page >= pages ? 'disabled' : ''}>较旧 ›</button></div>`
    : `<div class="empty">${S().empty}<span>暂无日志</span></div>`;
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
    { path: 'api_key', label: '网关 / 面板密钥', type: 'secret', env: 'Q2A_API_KEY', desc: '客户端调用 /v1/* 与登录面板都用这把 Key。留空 = 不鉴权（仅限本机）。' },
    { path: 'default_model', label: '默认模型', type: 'text', env: 'Q2A_DEFAULT_MODEL', desc: '请求缺 model 或写 auto 时使用。', placeholder: 'DeepSeek-Flash' },
    { path: 'auth_dir', label: '账号目录', type: 'text', env: 'Q2A_AUTH_DIR', desc: 'accounts/<uid>.json 所在目录。', restart: true },
    { path: 'state_file', label: '状态文件', type: 'text', env: 'Q2A_STATE_FILE', desc: '账号池状态、用量台账、请求归档的落盘基准路径。', restart: true },
  ] },
  { key: 'upstream', title: '上游连接与超时', desc: 'SophNet 三个接入面（推理 / 管理面 / 账户侧）的地址与超时时长。', icon: 'cloud', fields: [
    { path: 'upstream.llm_base', label: '推理基址', type: 'text', desc: 'OpenAI 兼容推理网关。', placeholder: 'https://api.sophnet.com' },
    { path: 'upstream.manage_base', label: '管理面基址', type: 'text', desc: 'open-apis：余额 / 定价 / 用量 / 账单。' },
    { path: 'upstream.account_base', label: '账户侧基址', type: 'text', desc: '登录 / 组织 / 项目 / 建 Key / 账单。' },
    { path: 'upstream.user_agent', label: '出站 User-Agent', type: 'text', desc: '请求上游时携带的 UA。' },
    { path: 'upstream.timeout_seconds', label: '请求超时', type: 'number', unit: '秒', min: 1, max: 3600, desc: '非流式请求的总超时。' },
    { path: 'upstream.header_timeout_seconds', label: '响应头超时', type: 'number', unit: '秒', min: 1, max: 3600, desc: '等待上游返回响应头的上限。' },
    { path: 'upstream.idle_timeout_seconds', label: '流空闲超时', type: 'number', unit: '秒', min: 1, max: 3600, desc: '流式响应两帧之间允许的最长间隔。' },
  ] },
  { key: 'pool', title: '账号池调度与熔断', desc: '并发控制、失败熔断、降权与冷却策略。', icon: 'shield', fields: [
    { path: 'pool.max_in_flight', label: '单账号最大在途', type: 'number', unit: '个', min: 0, max: 64, desc: '同一账号同时处理的请求数上限。' },
    { path: 'pool.breaker_threshold', label: '熔断阈值', type: 'number', unit: '次', min: 1, max: 100, desc: '连续错误达到该次数后熔断该账号。' },
    { path: 'pool.breaker_cooldown', label: '熔断冷却', type: 'duration', desc: '首次熔断的冷却时长。' },
    { path: 'pool.breaker_cooldown_max', label: '熔断冷却封顶', type: 'duration', desc: '连续熔断时冷却时长指数退避的上限。' },
    { path: 'pool.degrade_threshold', label: '降权阈值', type: 'number', unit: '次', min: 1, max: 100, desc: '连续限流/降权达到该次数后进入冷却。' },
    { path: 'pool.degrade_cooldown', label: '降权冷却', type: 'duration', desc: '首次降权冷却时长。' },
    { path: 'pool.degrade_cooldown_max', label: '降权冷却封顶', type: 'duration', desc: '降权冷却退避上限。' },
    { path: 'pool.idle_weight_per_hour', label: '空闲加权 / 小时', type: 'float', min: 0, max: 100, step: 0.1, desc: '账号空闲每小时增加的选择权重。' },
    { path: 'pool.idle_weight_max', label: '空闲加权上限', type: 'float', min: 0, max: 1000, step: 0.5, desc: '空闲加权的最大值。' },
  ] },
  { key: 'cooldown', title: '冷却策略', desc: '额度不足与软限流时的冷却时长。', icon: 'clock', fields: [
    { path: 'cooldown.plan_credit', label: '额度不足冷却', type: 'duration', desc: '上游返回 plan_credit（额度不足）后该账号冷却多久。' },
    { path: 'cooldown.soft_rate', label: '软限流冷却基数', type: 'duration', desc: '上游返回限流时的首次冷却时长。' },
    { path: 'cooldown.soft_rate_max', label: '软限流冷却封顶', type: 'duration', desc: '连续限流时冷却退避的上限。' },
  ] },
  { key: 'schedule', title: '定时任务', desc: '余额与用量账单的周期刷新，以及余额刷新的并发节奏。', icon: 'refresh', fields: [
    { path: 'schedule.balance_refresh_enabled', label: '周期刷新余额', type: 'switch', desc: '开启后按设定间隔刷新组织余额。' },
    { path: 'schedule.balance_refresh_minutes', label: '余额刷新间隔', type: 'number', unit: '分钟', min: 1, max: 1440, desc: '建议 5 ~ 30 分钟。' },
    { path: 'schedule.usage_pull_enabled', label: '周期拉取用量账单', type: 'switch', desc: '通过管理面拉取用量账单快照。' },
    { path: 'schedule.usage_pull_minutes', label: '用量拉取间隔', type: 'number', unit: '分钟', min: 1, max: 1440, desc: '' },
    { path: 'schedule.balance_refresh.concurrency', label: '刷新并发数', type: 'number', unit: '个', min: 1, max: 8, desc: '同时刷新多少个账号（上限 8）。' },
    { path: 'schedule.balance_refresh.gap_min_seconds', label: '账号间最小间隔', type: 'float', unit: '秒', min: 0, max: 300, step: 0.1, desc: '两个账号刷新之间的最短停顿。' },
    { path: 'schedule.balance_refresh.gap_max_seconds', label: '账号间最大间隔', type: 'float', unit: '秒', min: 0, max: 300, step: 0.1, desc: '随机停顿上限，不能小于最小间隔。' },
  ] },
  { key: 'session', title: '会话粘性', desc: '同一会话的请求优先落到同一账号，命中缓存。', icon: 'layers', fields: [
    { path: 'session_sticky.enabled', label: '启用会话粘性', type: 'switch', desc: '' },
    { path: 'session_sticky.ttl', label: '粘性有效期', type: 'duration', desc: '同一会话保持粘到同一账号的时长。' },
    { path: 'session_sticky.gc_interval', label: '过期清理间隔', type: 'duration', desc: '清理过期会话记录的周期（修改后需重启）。', restart: true },
  ] },
  { key: 'prompt', title: '提示词处理', desc: '对 system prompt 的处理模式。', icon: 'list', fields: [
    { path: 'prompt.mode', label: '处理模式', type: 'select', options: [['passthrough', '原样透传（passthrough）'], ['custom', '替换为自定义（custom）'], ['append', '追加到末尾（append）']], desc: 'custom / append 时需要指定提示词文件。' },
    { path: 'prompt.file', label: '提示词文件', type: 'text', desc: '仅 custom / append 模式使用；空 = 使用内置默认提示词。', placeholder: '留空使用内置' },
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
  root.innerHTML = `<div id="cfgWrap">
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
    'pool.max_in_flight': 3, 'pool.breaker_threshold': 3, 'pool.breaker_cooldown': '10m', 'pool.breaker_cooldown_max': '2h',
    'pool.degrade_threshold': 5, 'pool.degrade_cooldown': '10m', 'pool.degrade_cooldown_max': '2h', 'pool.idle_weight_per_hour': 0.5, 'pool.idle_weight_max': 5,
    'cooldown.plan_credit': '12h', 'cooldown.soft_rate': '10s', 'cooldown.soft_rate_max': '60s',
    'schedule.balance_refresh_enabled': true, 'schedule.balance_refresh_minutes': 5, 'schedule.usage_pull_enabled': true, 'schedule.usage_pull_minutes': 10,
    'schedule.balance_refresh.concurrency': 1, 'schedule.balance_refresh.gap_min_seconds': 1, 'schedule.balance_refresh.gap_max_seconds': 2,
    'session_sticky.enabled': true, 'session_sticky.ttl': '30m', 'session_sticky.gc_interval': '5m',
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
  services: viewServices,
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
  reloadCurrent();
}
function reloadCurrent() { loadView(currentView).catch(e => { if (e.message !== 'unauthorized') toast(e.message, 'err'); }); }

function handleClick(e) {
  // 通用分页 / 排序（客户端表格）
  const sbtn = e.target.closest('[data-tsort]');
  if (sbtn) { onTableSort(sbtn.dataset.tsort); return; }
  const pbtn = e.target.closest('[data-tpage]');
  if (pbtn && pbtn.dataset.tpage) {
    const st = pageStateFor(currentView);
    if (st) { st.page = Math.max(1, parseInt(pbtn.dataset.tpage, 10) || 1); }
    const vr = document.querySelector('#viewRoot');
    if (currentView === 'accounts' && vr._accFilter) vr._accFilter();
    else if (currentView === 'balance' && vr._balFilter) vr._balFilter();
    else if (currentView === 'billing') { const bb = $('billBody'); if (bb && bb._daysFilter) bb._daysFilter(); else reloadCurrent(); }
    else reloadCurrent();
    return;
  }
  // 请求记录表头排序
  const rq = e.target.closest('[data-rqsort]');
  if (rq) { const st = QS.requests; if (st.sort === rq.dataset.rqsort) st.dir = st.dir === 'desc' ? 'asc' : 'desc'; else { st.sort = rq.dataset.rqsort; st.dir = 'desc'; } st.page = 1; reloadCurrent(); return; }
  // 导航
  const nav = e.target.closest('.nav a[data-v]');
  if (nav) { switchView(nav.dataset.v); return; }
  const go = e.target.closest('[data-go]');
  if (go) { switchView(go.dataset.go); return; }
  // 覆盖层关闭
  if (e.target.matches('[data-ovl]') || e.target.closest('[data-ovl-close]')) { closeOverlay(); drawerUid = null; return; }
  // 确认弹窗（按钮必须先于 backdrop 判断）
  const cm = e.target.closest('[data-cm]');
  if (cm) {
    const root = $('overlayRoot');
    const v = cm.dataset.cm === '1';
    const fn = root._cm; root._cm = null; root.innerHTML = '';
    if (fn) fn(v);
    return;
  }
  const cp = e.target.closest('[data-cp]');
  if (cp) {
    const root = $('overlayRoot');
    const inp = $('cPrompt'); const v = cp.dataset.cp === '1' ? (inp ? inp.value : '') : null;
    const fn = root._cp; root._cp = null; root.innerHTML = '';
    if (fn) fn(v);
    return;
  }
  // 点确认框背景 = 取消
  if (e.target.matches('[data-cmodal]')) { const r = $('overlayRoot'); const fn = r._cm || r._cp; r._cm = null; r._cp = null; r.innerHTML = ''; if (fn) fn(false); return; }
  // 表格行点击（账号行）
  const row = e.target.closest('tr[data-trow]');
  if (row && !e.target.closest('button, a, input, select')) { if (currentView === 'accounts') openAccount(row.dataset.trow); return; }
  // 按钮动作
  const btn = e.target.closest('[data-act]');
  if (!btn) return;
  const act = btn.dataset.act, uid = btn.dataset.uid;
  dispatchAct(act, btn, uid).catch(err => { if (err.message !== 'unauthorized') toast(err.message || String(err), 'err'); });
}

function setPagerSize(size) {
  const st = pageStateFor(currentView);
  if (!st) return;
  st.size = size; st.page = 1;
  if (currentView === 'requests') { $('reqToolbar') && (document.querySelector('#reqToolbar').remove()); }
  reloadCurrent();
}

async function dispatchAct(act, btn, uid) {
  // 账号/Key 动作
  if (act.startsWith('acc-') || act.startsWith('key-') || act.startsWith('keys-') || act.startsWith('reauth-')) {
    if (act === 'acc-open') { openAccount(uid); return; }
    if (act === 'acc-new') { openAddAccount(); return; }
    if (act === 'acc-refresh-all') { toast('正在刷新全部余额…', ''); const r = await api('/panel/api/balance', { method: 'POST' }); toast('刷新完成：成功 ' + (r.ok ?? '?') + ' / 失败 ' + (r.failed ?? '?'), (r.failed ? 'err' : 'ok')); reloadCurrent(); return; }
    if (act === 'reauth-options') { await reauthOptions(uid); return; }
    if (act === 'reauth-verify') { await reauthVerify(uid); return; }
    await accountAction(act, uid); return;
  }
  if (act.startsWith('add-')) { await addAccountAction(act); return; }
  if (act === 'req-clear') { QS.requests = { page: 1, size: QS.requests.size || 20, sort: 'time', dir: 'desc', q: '', account: '', model: '', outcome: '', from: '', to: '' }; reloadCurrent(); return; }
  if (act === 'req-detail') { showReqDetail(btn.dataset.exp); return; }
  if (act === 'bill-query') {
    const st = QS.billing; st.uid = $('billUid').value; st.begin = $('billBegin').value; st.end = $('billEnd').value; st.page = 1;
    // 重新渲染：清掉缓存的头部标记，强制重建
    const rh = document.querySelector('#viewRoot'); if (rh) rh.innerHTML = ''; reloadCurrent(); return;
  }
  if (act === 'bal-flow-reload') { await loadBalanceDetails(uid, 'balFlowBox', 20); return; }
  if (act === 'bal-refresh') { toast('正在刷新余额…', ''); const r = await api('/panel/api/balance', { method: 'POST' }); toast('刷新完成：成功 ' + (r.ok ?? '?') + ' / 失败 ' + (r.failed ?? '?'), (r.failed ? 'err' : 'ok')); reloadCurrent(); return; }
  if (act === 'bal-threshold') {
    const cur = btn.dataset.cur || '0';
    const v = await promptModal('设置余额提醒阈值', '输入当余额低于此值时提醒的金额（CNY）', '例如 10', cur);
    if (v === null) return;
    const n = Number(v); if (isNaN(n) || n < 0) { toast('请输入有效金额', 'err'); return; }
    await api('/panel/api/accounts/' + encodeURIComponent(uid) + '/threshold', { method: 'POST', body: JSON.stringify({ threshold: n }) });
    toast('阈值已更新', 'ok'); reloadCurrent(); return;
  }
  if (act === 'svc-reload') { const st = qs('services', { page: 1, size: 20, sort: 'uid', dir: 'asc', q: '' }); const q = document.querySelector('[data-svc-q]'); if (q) st.q = q.value; await loadServicesData(st); return; }
  if (act === 'log-reload') { reloadCurrent(); return; }
  if (act === 'cfg-save') { await saveConfigUI(); return; }
  if (act === 'cfg-reload') { await viewConfig(document.querySelector('#viewRoot')); toast('已重新加载', ''); return; }
  if (act === 'cfg-reset') { cfgData = JSON.parse(cfgOriginal); await viewConfig(document.querySelector('#viewRoot')); toast('已恢复为磁盘上的已保存配置', ''); return; }
  if (act === 'cfg-defaults') { resetGroupDefaults(btn.dataset.grp); return; }
  if (act === 'cfg-apply-json') { applyCfgJson(); return; }
  if (act === 'cfg-copy-secret') { const p = btn.dataset.path; const v = getPath(cfgData, p) || ''; try { await navigator.clipboard.writeText(v); toast('已复制到剪贴板', 'ok'); } catch (e) { toast('复制失败，请手动选择', 'err'); } return; }
}

/* ── 输入 / 选择事件委托 ──────────────────────────────── */
let debounceTimer = null;
function debounce(fn, ms) { clearTimeout(debounceTimer); debounceTimer = setTimeout(fn, ms || 250); }

function handleInput(e) {
  const t = e.target;
  const v = currentView;
  if (v === 'accounts') {
    if (t.matches('[data-acc-q]')) { const st = QS.accounts; st.q = t.value; st.page = 1; debounce(() => { const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); }); return; }
    return;
  }
}

function handleChange(e) {
  const t = e.target;
  const v = currentView;
  if (t.matches('[data-tpsize]')) { setPagerSize(parseInt(t.value, 10) || 20); return; }
  if (v === 'accounts' && t.matches('[data-acc-state]')) { const st = QS.accounts; st.state = t.value; st.page = 1; const r = document.querySelector('#viewRoot'); if (r && r._accFilter) r._accFilter(); return; }
}

function filterModelTable() {
  const st = QS.models; const kw = st.q.trim().toLowerCase();
  const rows = lastModelsFilter();
  const el = $('modTable'); if (el && el._cols) el.innerHTML = clientTable(rows, el._cols, st, kw, { empty: '没有匹配的模型' });
}
let __models = [];
function lastModelsFilter() {
  const st = QS.models; const kw = st.q.trim().toLowerCase();
  return __models.filter(m => {
    if (st.fn && (m.function || '其他') !== st.fn) return false;
    if (kw && ![m.id, m.name, m.upstream_key, m.function].join(' ').toLowerCase().includes(kw)) return false;
    return true;
  });
}

/* ── 初始化 ───────────────────────────────────────────── */
function initEvents() {
  $('navList').addEventListener('click', handleClick);
  $('viewRoot').addEventListener('click', handleClick);
  $('viewRoot').addEventListener('input', handleInput);
  $('viewRoot').addEventListener('change', handleChange);
  $('overlayRoot').addEventListener('click', handleClick);
  $('overlayRoot').addEventListener('keydown', e => { const t = e.target; if (t.id === 'cPrompt' && e.key === 'Enter') { const cp = document.querySelector('[data-cp="1"]'); if (cp) cp.click(); } });
  document.addEventListener('keydown', e => { if (e.key === 'Escape') { const ov = document.querySelector('[data-ovl],[data-cmodal]'); if (ov) closeOverlay(); } });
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
