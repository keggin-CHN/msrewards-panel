const PANEL_TOKEN = document.querySelector('meta[name="panel-token"]')?.content || '';

const state = {
  tab: 'overview',
  range: '7d',
  overview: null,
  runs: [],
  selectedRunId: null,
  liveMode: true,
  liveLines: [],
  runLines: [],
  eventSource: null,
  config: null,
  nextRunEpoch: null,
};

const $ = (s, root = document) => root.querySelector(s);
const $$ = (s, root = document) => Array.from(root.querySelectorAll(s));
const esc = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const stripEmoji = (s) => String(s ?? '').replace(/[\u{1F300}-\u{1FAFF}\u{2300}-\u{23FF}\u{2600}-\u{27BF}\uFE0F]/gu, '').trim();

function toast(msg, kind = '') {
  const el = document.createElement('div');
  el.className = `toast ${kind}`;
  el.textContent = msg;
  $('#toast-wrap').appendChild(el);
  setTimeout(() => { el.style.opacity = '0'; setTimeout(() => el.remove(), 220); }, 3600);
}

async function apiGet(path) {
  const r = await fetch(path, { cache: 'no-store' });
  const j = await r.json();
  if (!r.ok || j.ok === false) throw new Error(j.error || `HTTP ${r.status}`);
  return j;
}

async function apiPost(path, body = {}) {
  const r = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Panel-Token': PANEL_TOKEN },
    body: JSON.stringify(body),
  });
  const j = await r.json();
  if (!r.ok && j.ok === false) throw new Error(j.error || `HTTP ${r.status}`);
  return j;
}

/* ============ Navigation ============ */
function switchTab(tab) {
  state.tab = tab;
  $$('#main-nav .nav-link').forEach(b => b.classList.toggle('active', b.dataset.tab === tab));
  $$('.view').forEach(v => v.classList.toggle('active', v.id === `view-${tab}`));
  if (tab === 'logs') {
    loadRuns();
    ensureSSE();
  } else if (tab === 'settings') {
    loadConfig();
  } else if (tab === 'auth') {
    loadConfig();
    loadCDPConfig();
  } else if (tab === 'diag') {
    refreshHealth();
  }
}
$$('#main-nav .nav-link').forEach(b => b.onclick = () => switchTab(b.dataset.tab));

/* ============ Overview ============ */
const formatNum = (n) => Number(n || 0).toLocaleString('zh-CN');
function formatDur(sec) {
  sec = Math.round(Number(sec || 0));
  if (sec < 60) return `${sec}s`;
  return `${Math.floor(sec / 60)}m ${sec % 60}s`;
}

function updateCountdown() {
  const el = $('#next-run-text');
  if (!state.nextRunEpoch) { el.textContent = '下次运行 · --'; return; }
  const diff = Math.round((state.nextRunEpoch - Date.now()) / 1000);
  if (diff <= 0) { el.textContent = '下次运行 · 即将触发'; return; }
  el.textContent = `下次运行 · ${Math.floor(diff / 60)}分${String(diff % 60).padStart(2, '0')}秒`;
}
setInterval(updateCountdown, 1000);

function renderOverview(data) {
  state.overview = data;
  const h = data.health || {};
  const task = h.task || {};
  const prox = h.proxifier || {};
  const cdp = h.cdp || {};

  // Status strip (minimal ink / hollow / mauve marks)
  const stEl = $('#st-state');
  if (task.state === 'Running') {
    stEl.className = 'status-item is-accent';
    stEl.innerHTML = '<span class="mark running"></span><span>运行中</span>';
  } else if (task.state === 'Disabled') {
    stEl.className = 'status-item';
    stEl.innerHTML = '<span class="mark hollow"></span><span>已暂停</span>';
  } else if (task.state === 'Ready') {
    stEl.className = 'status-item is-ok';
    stEl.innerHTML = '<span class="mark"></span><span>待命中</span>';
  } else {
    stEl.className = 'status-item';
    stEl.innerHTML = `<span class="mark hollow"></span><span>${esc(task.state || '未知')}</span>`;
  }

  const regEl = $('#st-region');
  regEl.className = `status-item ${data.regionOk === true ? 'is-ok' : data.regionOk === false ? 'is-accent' : ''}`;
  regEl.textContent = data.regionOk === true ? '出口 · CN' : data.regionOk === false ? '出口 · 异常' : '出口 · 待测';

  const pxEl = $('#st-proxifier');
  pxEl.className = `status-item ${prox.running && prox.hasRewardsRule ? 'is-ok' : 'is-accent'}`;
  pxEl.textContent = prox.running ? (prox.hasRewardsRule ? 'Proxifier · 就绪' : 'Proxifier · 缺规则') : 'Proxifier · 未运行';

  const port = cdp.port || 9224;
  const cdpEl = $('#st-cdp');
  cdpEl.className = `status-item ${cdp.online && cdp.earnTabOpen ? 'is-ok' : ''}`;
  cdpEl.textContent = cdp.online ? (cdp.earnTabOpen ? `CDP ${port} · 已连接` : `CDP ${port} · 缺 /earn`) : `CDP ${port} · 离线`;

  if (task.nextRunTime && task.state !== 'Disabled') {
    state.nextRunEpoch = new Date(task.nextRunTime.replace(' ', 'T')).getTime();
  } else {
    state.nextRunEpoch = null;
  }
  updateCountdown();

  const nowDate = (data.now || '').slice(0, 10).replaceAll('-', '.');
  $('#hero-kicker').textContent = `DAILY LEDGER · ${nowDate || 'TODAY'}`;
  $('#side-updated').textContent = `SYNC ${data.now?.slice(11) || ''}`;
  $('#kpi-points').textContent = data.points > 0 ? formatNum(data.points) : '--';

  const tEarn = data.todayEarned || 0;
  const yDelta = data.yesterdayDelta || 0;
  $('#hero-lead').textContent = `今日净增 ${tEarn >= 0 ? '+' : ''}${tEarn} 分，昨日 ${yDelta >= 0 ? '+' : ''}${yDelta} 分，已连续打卡 ${data.streakDays || '--'} 天。核心任务已达标 ${data.goalsDone || 0}/${data.goalsTotal || 6}，点击下方任意条目可查看详情与真实日志根因。`;

  $('#kpi-today').textContent = `${tEarn >= 0 ? '+' : ''}${tEarn}`;
  $('#kpi-today-runs').textContent = `今日运行 ${data.todayRuns || 0} 轮 · 累计 ${data.totalRuns || 0} 轮`;

  $('#kpi-streak').textContent = data.streakDays > 0 ? `${data.streakDays} 天` : '--';
  $('#kpi-sign-sub').textContent = data.tasks?.signOk ? `今日签到已完成 (+${data.tasks.signPoint || 10})` : '今日签到待完成';

  $('#kpi-goals').textContent = `${data.goalsDone || 0} / ${data.goalsTotal || 6}`;
  $('#kpi-dpl').textContent = `部署版本 ${data.dpl || '--'}`;

  const lr = data.latestRun;
  if (lr) {
    $('#kpi-last-dur').textContent = formatDur(lr.durationSec);
    $('#kpi-last-sub').textContent = `${lr.startTime.slice(11, 16)} · 警 ${lr.warnCount} / 错 ${lr.errCount}`;
    $('#latest-run-time').textContent = `${lr.startTime}`;
    const stText = lr.status === 'ok' ? '正常结束' : lr.status === 'running' ? '运行中' : lr.status === 'aborted' ? '已中止' : '异常';
    $('#latest-run-body').innerHTML = `
      <div class="band-kv"><div class="band-k">STATUS</div><div class="band-v">${esc(stText)}</div></div>
      <div class="band-kv"><div class="band-k">DURATION</div><div class="band-v">${formatDur(lr.durationSec)}</div></div>
      <div class="band-kv"><div class="band-k">INITIAL BALANCE</div><div class="band-v">${lr.initialPoints ? formatNum(lr.initialPoints) : '--'}</div></div>
      <div class="band-kv"><div class="band-k">CDP CHANNEL</div><div class="band-v">${lr.cdpConnected ? '已接入' : '未连接'}</div></div>
      <div class="band-kv"><div class="band-k">PROMOS</div><div class="band-v">${esc(lr.promosSummary || (lr.promosOk ? '已完成' : '--'))}</div></div>
      <div class="band-kv"><div class="band-k">WARNINGS / ERRORS</div><div class="band-v">${lr.warnCount} / ${lr.errCount}</div></div>
      <div class="band-kv" style="grid-column: 1 / -1"><div class="band-k">TASK SCHEDULER</div><div class="band-v">${esc(lr.abortReason || task.lastResultText || '--')}</div></div>
    `;
  } else {
    $('#kpi-last-dur').textContent = '--';
    $('#kpi-last-sub').textContent = '暂无记录';
    $('#latest-run-time').textContent = '--';
    $('#latest-run-body').innerHTML = '<div class="band-muted">暂无运行记录。</div>';
  }

  // 2-Column Editorial Task Index (all 10 clickable)
  const tk = data.tasks || {};
  const desktopDone = tk.desktopOk ? 1 : 0;
  const exploreMax = tk.exploreMax || 4;
  const cards = [
    { key: 'read', name: '每日阅读', done: tk.readDone || 0, max: tk.readMax || 30, ok: tk.readOk, detail: `App 通道阅读进度 ${tk.readDone || 0} / ${tk.readMax || 30} 积分` },
    { key: 'search', name: 'PC 搜索', done: tk.searchDone || 0, max: tk.searchMax || 120, ok: tk.searchOk, detail: `桌面端搜索配额 ${tk.searchDone || 0} / ${tk.searchMax || 120} 积分` },
    { key: 'edge', name: 'Edge 浏览连签', done: tk.edgeDone || 0, max: tk.edgeMax || 6, ok: tk.edgeOk, detail: `DAPI 分次上报 ${tk.edgeDone || 0} / ${tk.edgeMax || 6} 次` },
    { key: 'sign', name: '每日签到', done: tk.signOk ? 1 : 0, max: 1, ok: tk.signOk, detail: tk.signOk ? `App 静默签入已完成（+${tk.signPoint || 10} 分）` : '等待下一轮签入' },
    { key: 'dailyset', name: '每日活动', done: tk.dailySetOk ? 3 : (tk.dailySetDone || 0), max: 3, ok: tk.dailySetOk, detail: tk.dailySetOk ? 'Daily Set 三项任务已全部完成' : `已处理 ${tk.dailySetDone || 0} / 3 张卡片` },
    { key: 'promos', name: '活动卡片', done: tk.promosOk ? 1 : 0, max: 1, ok: tk.promosOk, detail: tk.promosOk ? 'DAPI 与 CDP 真实点击均已服务端确认' : '待扫描或存在等级门槛卡' },
    { key: 'explore', name: '在必应上浏览', done: tk.exploreDone || 0, max: exploreMax, ok: tk.exploreOk, detail: stripEmoji(tk.exploreStatus) || `ExploreOnBing ${tk.exploreDone || 0} / ${exploreMax}` },
    { key: 'monthly', name: '月度计划', done: tk.monthlyDone || 0, max: tk.monthlyMax || 9, ok: tk.monthlyMax > 0 && tk.monthlyDone >= tk.monthlyMax, detail: stripEmoji(tk.monthlyStatus) || `${tk.monthlyDone || 0} / ${tk.monthlyMax || 9}（子项按天解锁）` },
    { key: 'desktop', name: '桌面专属任务', done: desktopDone, max: 1, ok: !!tk.desktopOk, restricted: !tk.desktopOk, detail: stripEmoji(tk.desktopStatus) || (tk.desktopOk ? '今日已解锁全部完成' : '待核验或需桌面通道触发') },
    { key: 'claim', name: '首页待领积分', done: tk.claimOk ? 1 : 0, max: 1, ok: tk.claimOk, restricted: !tk.claimOk, detail: stripEmoji(tk.claimStatus) || '点击查看源码与通道诊断原因' },
  ];

  $('#task-grid').innerHTML = cards.map((c, i) => {
    const pct = c.max > 0 ? Math.min(100, Math.round((c.done / c.max) * 100)) : 0;
    const stCls = c.ok ? 'ok' : c.restricted ? 'restricted' : '';
    const stTxt = c.ok ? 'COMPLETED' : c.restricted ? 'RESTRICTED' : 'IN PROGRESS';
    return `<article class="task-card" role="button" tabindex="0" data-task-key="${c.key}">
      <div class="task-idx">${String(i + 1).padStart(2, '0')}</div>
      <div>
        <div class="task-top">
          <div class="task-name">${esc(c.name)}</div>
          <div class="task-status ${stCls}">${stTxt}</div>
        </div>
        <p class="task-detail">${esc(c.detail)}</p>
        <div class="task-meter"><div class="task-meter-fill ${c.restricted ? 'restricted' : ''}" style="width:${pct}%"></div></div>
        <div class="task-foot">
          <span>${c.done} / ${c.max} (${pct}%)</span>
          <span class="task-more">${c.restricted ? '查看失败原因 →' : '查看详情 →'}</span>
        </div>
      </div>
    </article>`;
  }).join('');

  $$('#task-grid .task-card').forEach(card => {
    card.onclick = () => openTaskDetail(card.dataset.taskKey);
    card.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); openTaskDetail(card.dataset.taskKey); } };
  });

  if (state.tab === 'auth' || state.tab === 'diag' || state.tab === 'settings') {
    renderHealthBoxes(h, data.secrets);
  }
}

async function refreshOverview() {
  try {
    renderOverview(await apiGet('/api/overview'));
  } catch (_) {
    const stEl = $('#st-state');
    stEl.className = 'status-item is-accent';
    stEl.innerHTML = '<span class="mark mauve"></span><span>面板断线</span>';
  }
}

/* ============ Editorial 1px SVG Line Chart ============ */
async function loadSeries() {
  try {
    const res = await apiGet(`/api/series?range=${encodeURIComponent(state.range)}`);
    renderChart(res.points || []);
  } catch (_) {}
}

function renderChart(pts) {
  const wrap = $('#points-chart');
  if (!pts.length) {
    wrap.innerHTML = '<div class="empty-hint" style="padding:80px 0;text-align:center">暂无足够积分历史数据。</div>';
    return;
  }
  const W = Math.max(wrap.clientWidth || 580, 300);
  const H = 230;
  const pad = { l: 54, r: 16, t: 18, b: 30 };
  const iw = W - pad.l - pad.r;
  const ih = H - pad.t - pad.b;

  const vals = pts.map(p => p.points);
  let minV = Math.min(...vals);
  let maxV = Math.max(...vals);
  if (minV === maxV) { minV -= 50; maxV += 50; }
  else { const margin = Math.max(10, Math.round((maxV - minV) * 0.14)); minV -= margin; maxV += margin; }

  const x = (i) => pad.l + (pts.length === 1 ? iw / 2 : (i / (pts.length - 1)) * iw);
  const y = (v) => pad.t + ih - ((v - minV) / (maxV - minV)) * ih;

  const linePath = pts.map((p, i) => `${i === 0 ? 'M' : 'L'}${x(i).toFixed(1)},${y(p.points).toFixed(1)}`).join(' ');

  const gridLines = [0, 0.5, 1].map(f => {
    const val = Math.round(minV + (maxV - minV) * f);
    const yy = y(val).toFixed(1);
    return `<line x1="${pad.l}" y1="${yy}" x2="${W - pad.r}" y2="${yy}" stroke="rgba(28,28,28,0.1)" stroke-width="1"/>
      <text x="${pad.l - 10}" y="${Number(yy) + 4}" text-anchor="end" font-family="Georgia,serif" font-size="11" fill="#6b7280">${val.toLocaleString()}</text>`;
  }).join('');

  const xLabels = [];
  const maxLabels = W < 420 ? 3 : 5;
  const step = Math.max(1, Math.ceil(pts.length / (maxLabels - 1)));
  let lastLabelX = -999;
  for (let i = 0; i < pts.length; i += step) {
    const lx = x(i);
    const isLast = i === pts.length - 1;
    if (!isLast && x(pts.length - 1) - lx < 88) continue;
    if (lx - lastLabelX < 84) continue;
    const anchor = i === 0 ? 'start' : (isLast ? 'end' : 'middle');
    xLabels.push(`<text x="${lx.toFixed(1)}" y="${H - 8}" text-anchor="${anchor}" font-size="10" letter-spacing="0.04em" fill="#6b7280">${esc(pts[i].time.slice(5, 16))}</text>`);
    lastLabelX = lx;
  }
  if (pts.length > 1 && x(pts.length - 1) - lastLabelX >= 84) {
    const li = pts.length - 1;
    xLabels.push(`<text x="${x(li).toFixed(1)}" y="${H - 8}" text-anchor="end" font-size="10" letter-spacing="0.04em" fill="#6b7280">${esc(pts[li].time.slice(5, 16))}</text>`);
  }

  const dots = pts.map((p, i) =>
    `<rect class="pt-dot" data-i="${i}" x="${(x(i) - 3).toFixed(1)}" y="${(y(p.points) - 3).toFixed(1)}" width="6" height="6" fill="#1c1c1c" stroke="#f9f8f6" stroke-width="1.5" style="cursor:pointer"/>`
  ).join('');

  wrap.innerHTML = `<svg viewBox="0 0 ${W} ${H}" width="100%" height="${H}">
    ${gridLines}
    <path d="${linePath}" fill="none" stroke="#1c1c1c" stroke-width="1.4" stroke-linejoin="miter"/>
    ${xLabels.join('')}
    ${dots}
  </svg>
  <div class="chart-tooltip" id="chart-tip"></div>`;

  const first = pts[0];
  const last = pts[pts.length - 1];
  const diff = last.points - first.points;
  $('#chart-caption').textContent = `${first.time.slice(5, 16)} — ${last.time.slice(5, 16)} · 区间净增 ${diff >= 0 ? '+' : ''}${diff.toLocaleString()} 分`;

  const tip = $('#chart-tip', wrap);
  $$('.pt-dot', wrap).forEach(dot => {
    dot.addEventListener('mouseenter', () => {
      dot.setAttribute('fill', '#816d70');
      const p = pts[Number(dot.dataset.i)];
      tip.textContent = `${p.time.slice(5, 16)} · ${p.points.toLocaleString()} (${p.delta >= 0 ? '+' : ''}${p.delta})`;
      tip.style.left = `${((Number(dot.getAttribute('x')) + 3) / W) * 100}%`;
      tip.style.top = `${Number(dot.getAttribute('y'))}px`;
      tip.style.opacity = '1';
    });
    dot.addEventListener('mouseleave', () => {
      dot.setAttribute('fill', '#1c1c1c');
      tip.style.opacity = '0';
    });
  });
}

$$('#series-range .range-btn').forEach(btn => {
  btn.onclick = () => {
    $$('#series-range .range-btn').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    state.range = btn.dataset.range;
    loadSeries();
  };
});

/* ============ Logs & SSE ============ */
async function loadRuns() {
  const d = $('#log-date-filter').value;
  try {
    const res = await apiGet(`/api/runs?limit=100${d ? '&date=' + encodeURIComponent(d) : ''}`);
    state.runs = res.runs || [];
    renderRunList();
  } catch (e) { toast(`加载历史失败: ${e.message}`, 'err'); }
}

function renderRunList() {
  const box = $('#run-list');
  if (!state.runs.length) { box.innerHTML = '<div class="empty-hint">暂无匹配轮次。</div>'; return; }
  box.innerHTML = state.runs.map(r => {
    const st = r.status === 'ok' ? 'OK' : r.status === 'running' ? 'RUN' : r.status === 'aborted' ? 'ABORT' : 'ERR';
    return `<div class="run-item ${state.selectedRunId === r.id ? 'active' : ''}" data-id="${esc(r.id)}" tabindex="0">
      <div class="run-item-top">
        <span>${esc(r.startTime.slice(5, 16))}</span>
        <span class="task-status ${r.status === 'ok' ? 'ok' : 'restricted'}">${st}</span>
      </div>
      <div class="run-item-sub">
        <span>${r.initialPoints ? r.initialPoints.toLocaleString() + ' 分' : '--'}</span>
        <span>${formatDur(r.durationSec)} · 警 ${r.warnCount} / 错 ${r.errCount}</span>
      </div>
    </div>`;
  }).join('');
  $$('.run-item', box).forEach(el => {
    el.onclick = () => selectRun(el.dataset.id);
    el.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); selectRun(el.dataset.id); } };
  });
}

async function selectRun(id) {
  state.selectedRunId = id;
  state.liveMode = false;
  $('#btn-back-live').hidden = false;
  $('#btn-download-log').hidden = false;
  $('#terminal-heading').textContent = `ARCHIVE · ${id}`;
  renderRunList();
  try {
    const res = await apiGet(`/api/runs/${encodeURIComponent(id)}/log`);
    state.runLines = res.lines || [];
    renderTerminal();
  } catch (e) { toast(e.message, 'err'); }
}

function backToLive() {
  state.selectedRunId = null;
  state.liveMode = true;
  $('#btn-back-live').hidden = true;
  $('#btn-download-log').hidden = true;
  $('#terminal-heading').textContent = 'LIVE STREAM · 实时日志';
  renderRunList();
  renderTerminal();
}
$('#btn-back-live').onclick = backToLive;
$('#btn-download-log').onclick = () => {
  if (state.selectedRunId) window.open(`/api/runs/${encodeURIComponent(state.selectedRunId)}/log?download=1`, '_blank');
};
$('#log-date-filter').onchange = loadRuns;
$('#log-level-filter').onchange = renderTerminal;
$('#log-query-filter').oninput = renderTerminal;

function renderTerminal() {
  const term = $('#log-terminal');
  const lf = $('#log-level-filter').value;
  const q = $('#log-query-filter').value.trim().toLowerCase();
  const src = state.liveMode ? state.liveLines : state.runLines;
  const filtered = src.filter(ln => {
    if (lf !== 'all' && ln.level !== lf) return false;
    if (q && !ln.text.toLowerCase().includes(q)) return false;
    return true;
  });
  term.innerHTML = filtered.length
    ? filtered.map(ln => `<div class="log-line ${ln.level}"><span class="log-num">${ln.index}</span><span class="log-txt">${esc(ln.text)}</span></div>`).join('')
    : '<div style="color:rgba(249,248,246,0.4);padding:16px">无匹配日志行。</div>';
  if ($('#log-autoscroll').checked) term.scrollTop = term.scrollHeight;
}

function ensureSSE() {
  if (state.eventSource) return;
  const badge = $('#sse-badge');
  const es = new EventSource('/api/logs/stream');
  state.eventSource = es;
  es.onopen = () => { badge.textContent = 'STREAM LIVE'; badge.className = 'sse-status'; };
  es.addEventListener('init', (ev) => { state.liveLines = JSON.parse(ev.data || '[]'); if (state.liveMode) renderTerminal(); });
  es.addEventListener('reset', () => { state.liveLines = []; if (state.liveMode) renderTerminal(); });
  es.addEventListener('lines', (ev) => {
    state.liveLines.push(...JSON.parse(ev.data || '[]'));
    if (state.liveLines.length > 800) state.liveLines.splice(0, state.liveLines.length - 800);
    if (state.liveMode) renderTerminal();
  });
  es.onerror = () => { badge.textContent = 'RECONNECTING'; badge.className = 'sse-status off'; };
}

$('#btn-jump-latest-log').onclick = async () => {
  switchTab('logs');
  if (state.overview?.latestRun?.id) {
    await loadRuns();
    selectRun(state.overview.latestRun.id);
  }
};

/* ============ Config & Settings ============ */
const TASK_DEFS = [
  ['MSR_TASK_SIGN', '每日签到', 'App 通道静默签入（+5–10 分）'],
  ['MSR_TASK_READ', '新闻阅读', '每日 10 篇阅读任务（30 分）'],
  ['MSR_TASK_SEARCH', 'PC 搜索', '桌面端必应搜索配额（120 分）'],
  ['MSR_TASK_EDGE', 'Edge 浏览连签', 'DAPI 分次上报 6 次'],
  ['MSR_TASK_PROMOS', '活动卡片', 'DAPI 领取 + CDP 真实点击带锁卡'],
  ['MSR_TASK_QUIZ', '测验答题', 'Daily Set 测验类卡片'],
  ['MSR_TASK_MONTHLY', '月度计划', '每月连环打卡（需 CDP 通道推进）'],
  ['MSR_TASK_EXPLORE', '在必应上浏览', 'ExploreOnBing 激活并直搜 cn.bing.com（单卡 +10 分）'],
  ['MSR_TASK_DESKTOPWEEKLY', '桌面专属任务', '已修复 XHR Cookie 注入，走 earn 页 + origin 提交'],
  ['MSR_TASK_CLAIMPOINTS', '首页待领积分', '已修复 pointClaim 大小写误判与 Cookie 注入'],
];
const SAFETY_DEFS = [
  ['MSR_REGION_CHECK', '锁定国区出口保护', '检测到非大陆 IP / 代理节点立刻停手'],
  ['MSR_ENABLE_CDP', '启用 CDP 真实点击通道', '配合独立调试浏览器同源执行'],
  ['MSR_QL_NOTIFY', '启用青龙通知接口', '本机运行通常保持关闭'],
];

async function loadConfig() {
  try {
    const [cfgRes, hRes] = await Promise.all([apiGet('/api/config'), apiGet('/api/health')]);
    state.config = cfgRes.config;
    renderConfigForm(cfgRes.config);
    renderHealthBoxes(hRes.health, cfgRes.config.secrets);
  } catch (e) { toast(`加载配置失败: ${e.message}`, 'err'); }
}

function renderToggleList(el, defs, vals) {
  el.innerHTML = defs.map(([k, title, desc]) => `
    <div class="toggle-row">
      <div>
        <div class="toggle-title">${esc(title)}</div>
        <div class="toggle-desc">${esc(desc)} · <code>${k}</code></div>
      </div>
      <label class="switch">
        <input type="checkbox" data-key="${k}" ${vals[k] === '1' ? 'checked' : ''} />
        <span class="slider"></span>
      </label>
    </div>`).join('');
}

function renderConfigForm(cfg) {
  const vals = cfg.values || {};
  renderToggleList($('#task-toggles'), TASK_DEFS, vals);
  renderToggleList($('#safety-toggles'), SAFETY_DEFS, vals);
  $('#cfg-span').value = vals.MSR_SPAN || 30;
  $('#cfg-round').value = vals.MSR_ROUND_MIN || 20;
  $('#cfg-hot-api').value = vals.MSR_HOT_API || 'offline';
}

$('#btn-save-config').onclick = async () => {
  const values = {};
  $$('#task-toggles input[type="checkbox"], #safety-toggles input[type="checkbox"]').forEach(cb => {
    values[cb.dataset.key] = cb.checked ? '1' : '0';
  });
  values.MSR_SPAN = String($('#cfg-span').value || 30);
  values.MSR_ROUND_MIN = String($('#cfg-round').value || 20);
  values.MSR_HOT_API = $('#cfg-hot-api').value;
  try {
    const res = await apiPost('/api/config', { values });
    toast(res.message || '配置已保存', 'ok');
    state.config = res.config;
    refreshOverview();
  } catch (e) { toast(e.message, 'err'); }
};

function renderHealthBoxes(h, sec) {
  const t = h?.task || {};
  const p = h?.proxifier || {};
  const c = h?.cdp || {};

  if ($('#btn-toggle-schedule')) {
    const isDis = t.state === 'Disabled';
    $('#btn-toggle-schedule').textContent = isDis ? '恢复启用' : '暂停计划';
    $('#btn-toggle-schedule').dataset.enable = isDis ? '1' : '0';
    $$('#interval-chips .range-btn').forEach(b => b.classList.toggle('active', Number(b.dataset.min) === t.intervalMinutes));
    $('#sched-meta').textContent = `状态 ${t.state || '--'} · 上次 ${t.lastRunTime || '--'}（${t.lastResultText || '--'}）· 开机触发 ${t.hasLogonTrigger ? '已开启' : '未开启'}`;
  }

  if (sec && $('#secret-meta-box')) {
    const km = (ok, label) => `<span class="key-mark ${ok ? '' : 'miss'}">${label} ${ok ? 'OK' : 'MISS'}</span>`;
    $('#secret-meta-box').innerHTML = `
      <div class="kv-row"><span class="kv-k">MSR_REFRESH_TOKEN</span><span class="kv-v ${sec.refreshTokenExists ? '' : 'is-mauve'}">${sec.refreshTokenExists ? `已配置（${sec.refreshTokenLen} 字符）` : '未配置'}</span></div>
      <div class="kv-row"><span class="kv-k">MSR_COOKIE</span><span class="kv-v ${sec.cookieExists ? '' : 'is-mauve'}">${sec.cookieExists ? `${sec.cookieCount} 项（${sec.cookieLen} 字符）` : '未配置'}</span></div>
      <div class="chip-row">${km(sec.hasU, '_U')}${km(sec.hasMsaAuth, '.MSA.Auth')}${km(sec.hasAnon, 'ANON')}${km(sec.hasWls, 'WLS')}${km(sec.hasRnS, 'rn_S')}</div>
    `;
  }

  if ($('#cdp-detail-box')) {
    const port = c.port || 9224;
    $('#cdp-detail-box').innerHTML = `
      <div class="kv-row"><span class="kv-k">127.0.0.1:${port}</span><span class="kv-v ${c.online ? '' : 'is-mauve'}">${c.online ? `在线（${esc(c.browser)}）` : '离线'}</span></div>
      <div class="kv-row"><span class="kv-k">/earn 登录标签</span><span class="kv-v ${c.earnTabOpen ? '' : 'is-mauve'}">${c.earnTabOpen ? '已打开' : '未打开'}</span></div>
      <div class="kv-row"><span class="kv-k">当前标签数</span><span class="kv-v">${c.tabCount || 0}</span></div>
    `;
  }

  if ($('#proxifier-box')) {
    $('#proxifier-box').innerHTML = `
      <div class="kv-row"><span class="kv-k">Proxifier 进程</span><span class="kv-v ${p.running ? '' : 'is-mauve'}">${p.running ? '运行中' : '未运行'}</span></div>
      <div class="kv-row"><span class="kv-k">Microsoft Rewards 直连</span><span class="kv-v ${p.hasRewardsRule ? '' : 'is-mauve'}">${p.hasRewardsRule ? '已配置' : '未检测到'}</span></div>
      <div class="kv-row"><span class="kv-k">出口探测直连 (node + panel)</span><span class="kv-v ${p.hasProbeRule ? '' : 'is-mauve'}">${p.hasProbeRule ? '已配置' : '未包含 msrewards-panel.exe'}</span></div>
      <div class="kv-row"><span class="kv-k">配置备份</span><span class="kv-v">${p.backupExists ? '存在 (.bak)' : '无'}</span></div>
      <div class="kv-row"><span class="kv-k">文件路径</span><span class="kv-v is-muted" style="font-size:12px;word-break:break-all">${esc(p.profilePath || '--')}</span></div>
    `;
  }
}

async function refreshHealth() {
  try {
    const res = await apiGet('/api/health?force=1');
    renderHealthBoxes(res.health, state.config?.secrets || state.overview?.secrets);
  } catch (e) { toast(e.message, 'err'); }
}
$('#btn-refresh-health').onclick = refreshHealth;

$('#btn-toggle-schedule').onclick = async () => {
  const enable = $('#btn-toggle-schedule').dataset.enable === '1';
  try {
    const res = await apiPost('/api/actions/toggle-schedule', { enable });
    toast(res.message);
    await Promise.all([refreshOverview(), refreshHealth()]);
  } catch (e) { toast(e.message, 'err'); }
};

$$('#interval-chips .range-btn').forEach(btn => {
  btn.onclick = async () => {
    try {
      const res = await apiPost('/api/actions/update-interval', { minutes: Number(btn.dataset.min) });
      toast(res.message);
      await Promise.all([refreshOverview(), refreshHealth()]);
    } catch (e) { toast(e.message, 'err'); }
  };
});

/* ============ Top Actions ============ */
$('#btn-run-now').onclick = async () => {
  try { toast((await apiPost('/api/actions/run-now')).message); setTimeout(refreshOverview, 1200); }
  catch (e) { toast(e.message, 'err'); }
};
$('#btn-stop').onclick = async () => {
  if (!confirm('确认停止当前正在运行的 MicrosoftRewardsLocal 任务？')) return;
  try { toast((await apiPost('/api/actions/stop')).message); setTimeout(refreshOverview, 1000); }
  catch (e) { toast(e.message, 'err'); }
};

async function runSelfCheck() {
  switchTab('auth');
  $('#selfcheck-output-card').hidden = false;
  $('#selfcheck-output').textContent = '正在执行 MSR_CHECK=1 node msrewards_ql.js …';
  try {
    const res = await apiPost('/api/actions/self-check');
    $('#selfcheck-output').textContent = res.output || res.error || '(无输出)';
    toast(res.ok ? '自检完成' : '自检返回异常', res.ok ? '' : 'err');
  } catch (e) {
    $('#selfcheck-output').textContent = e.message;
    toast(e.message, 'err');
  }
}
$('#btn-self-check').onclick = runSelfCheck;
$('#btn-auth-selfcheck').onclick = runSelfCheck;
$('#btn-close-selfcheck').onclick = () => { $('#selfcheck-output-card').hidden = true; };

async function openEdge() {
  try {
    toast((await apiPost('/api/actions/open-cdp-edge')).message);
    setTimeout(() => { refreshOverview(); refreshHealth(); }, 1800);
  } catch (e) { toast(e.message, 'err'); }
}
$('#btn-open-edge').onclick = openEdge;
$('#btn-auth-open-edge').onclick = openEdge;

/* ============ Secrets & HAR Drag-Drop ============ */
$('#btn-save-secrets').onclick = async () => {
  const refreshToken = $('#input-rt').value.trim();
  const cookie = $('#input-cookie').value.trim();
  if (!refreshToken && !cookie) { toast('请至少填写一项要更新的凭据', 'err'); return; }
  try {
    const res = await apiPost('/api/secrets', { refreshToken, cookie });
    $('#input-rt').value = '';
    $('#input-cookie').value = '';
    toast(res.message);
    if (state.config) state.config.secrets = res.secrets;
    renderHealthBoxes(state.overview?.health, res.secrets);
  } catch (e) { toast(e.message, 'err'); }
};

const dz = $('#har-dropzone');
const fileInput = $('#har-file-input');
dz.onclick = () => fileInput.click();
dz.onkeydown = (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); fileInput.click(); } };
dz.ondragover = (e) => { e.preventDefault(); dz.classList.add('drag'); };
dz.ondragleave = () => dz.classList.remove('drag');
dz.ondrop = (e) => {
  e.preventDefault();
  dz.classList.remove('drag');
  const f = e.dataTransfer?.files?.[0];
  if (f) uploadHAR(f);
};
fileInput.onchange = () => {
  const f = fileInput.files?.[0];
  if (f) uploadHAR(f);
  fileInput.value = '';
};

async function uploadHAR(file) {
  const out = $('#har-result');
  out.hidden = false;
  out.className = 'har-result';
  out.textContent = `正在内存解析 ${file.name} …`;
  try {
    const buf = await file.arrayBuffer();
    const r = await fetch('/api/secrets/import-har', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Panel-Token': PANEL_TOKEN },
      body: buf,
    });
    const j = await r.json();
    if (!r.ok || j.ok === false) throw new Error(j.error || `HTTP ${r.status}`);
    out.textContent = j.message;
    toast('MSR_COOKIE 已从 HAR 更新');
    if (state.config) state.config.secrets = j.secrets;
    renderHealthBoxes(state.overview?.health, j.secrets);
  } catch (e) {
    out.className = 'har-result err';
    out.textContent = e.message;
    toast(e.message, 'err');
  }
}

/* ============ Task Detail Drawer ============ */
function closeTaskDrawer() {
  $('#task-drawer').classList.remove('open');
  $('#task-drawer').setAttribute('aria-hidden', 'true');
  $('#task-drawer-backdrop').hidden = true;
}
$('#drawer-close').onclick = closeTaskDrawer;
$('#task-drawer-backdrop').onclick = closeTaskDrawer;
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape' && $('#task-drawer').classList.contains('open')) closeTaskDrawer();
});

async function openTaskDetail(key) {
  $('#task-drawer-backdrop').hidden = false;
  $('#task-drawer').classList.add('open');
  $('#task-drawer').setAttribute('aria-hidden', 'false');
  $('#drawer-title').textContent = '加载中…';
  $('#drawer-subtitle').textContent = '';
  $('#drawer-status-label').textContent = 'LOADING';
  $('#drawer-body').innerHTML = '<div class="empty-hint">正在从真实日志与状态文件分析原因…</div>';
  $('#drawer-foot').innerHTML = '';

  try {
    const d = await apiGet(`/api/tasks/${encodeURIComponent(key)}/detail`);
    $('#drawer-title').textContent = d.title;
    $('#drawer-subtitle').textContent = `${d.subtitle} · ${d.configKey || ''}`;
    const stMap = {
      ok: 'COMPLETED · 已完成',
      in_progress: 'IN PROGRESS · 进行中',
      restricted: 'RESTRICTED · 受限 / 未成功',
      failed: 'FAILED · 失败',
      disabled: 'DISABLED · 已关闭',
    };
    $('#drawer-status-label').textContent = stMap[d.status] || d.status.toUpperCase();

    const pct = d.max > 0 ? Math.min(100, Math.round((d.done / d.max) * 100)) : 0;
    const isRes = d.status === 'restricted' || d.status === 'failed';

    const causesHtml = (d.rootCauses || []).map(c => `
      <blockquote class="pull-quote ${esc(c.severity)}" style="margin:0">
        <div class="pull-quote-title"><span class="quote-mark">“</span>${esc(c.title)}</div>
        <div class="pull-quote-detail">${esc(c.detail)}</div>
      </blockquote>`).join('');

    const suggHtml = (d.suggestions || []).length
      ? `<div><div class="col-label">SUGGESTIONS · 处理建议</div><ul class="sugg-list">${d.suggestions.map(s => `<li>${esc(s)}</li>`).join('')}</ul></div>`
      : '';

    const tlHtml = (d.timeline || []).length
      ? `<div><div class="col-label">TIMELINE · 最近日志轨迹（点击跳转完整轮次）</div>
          <div class="drawer-timeline">${d.timeline.map(ev =>
            `<div class="tl-row ${esc(ev.level)}" data-run-id="${esc(ev.runId)}"><span class="tl-time">${esc(ev.time)}</span><span class="tl-txt">${esc(ev.text)}</span></div>`
          ).join('')}</div></div>`
      : `<div><div class="col-label">TIMELINE</div><div class="empty-hint">最近 24 轮中无匹配日志。</div></div>`;

    const rawHtml = d.rawState
      ? `<div><div class="col-label">STATE SNAPSHOT · 状态快照（脱敏）</div><pre class="pre-out" style="max-height:160px">${esc(JSON.stringify(d.rawState, null, 2))}</pre></div>`
      : '';

    $('#drawer-body').innerHTML = `
      <div>
        <div class="drawer-prog-top"><span>当前进度</span><span>${esc(d.progressText || '--')}</span></div>
        <div class="prog-bar"><div class="prog-fill ${isRes ? 'restricted' : ''}" style="width:${pct}%"></div></div>
      </div>
      <div>
        <div class="col-label">DIAGNOSIS · 根因分析</div>
        <div class="cause-list">${causesHtml}</div>
      </div>
      ${suggHtml}
      ${tlHtml}
      ${rawHtml}
    `;

    $$('#drawer-body .tl-row').forEach(row => {
      row.onclick = async () => {
        closeTaskDrawer();
        switchTab('logs');
        await loadRuns();
        selectRun(row.dataset.runId);
      };
    });

    const toggleLabel = d.enabled ? '关闭此任务' : '重新启用';
    const toggleVal = d.enabled ? '0' : '1';
    $('#drawer-foot').innerHTML = `
      <button class="text-link" id="dr-open-cdp">打开 CDP 浏览器</button>
      ${d.configKey ? `<button class="text-link ${d.enabled ? 'is-mauve' : ''}" id="dr-toggle-cfg">${toggleLabel}</button>` : ''}
      <button class="btn-lockup btn-compact" id="dr-run-now">立即运行 · RUN</button>
    `;
    $('#dr-open-cdp').onclick = openEdge;
    if ($('#dr-toggle-cfg')) {
      $('#dr-toggle-cfg').onclick = async () => {
        try {
          toast((await apiPost('/api/config', { values: { [d.configKey]: toggleVal } })).message);
          await refreshOverview();
          openTaskDetail(key);
        } catch (e) { toast(e.message, 'err'); }
      };
    }
    $('#dr-run-now').onclick = async () => {
      try {
        toast((await apiPost('/api/actions/run-now')).message);
        closeTaskDrawer();
        setTimeout(refreshOverview, 1200);
      } catch (e) { toast(e.message, 'err'); }
    };
  } catch (e) {
    $('#drawer-body').innerHTML = `<blockquote class="pull-quote err" style="margin:0"><div class="pull-quote-title">读取失败</div><div class="pull-quote-detail">${esc(e.message)}</div></blockquote>`;
  }
}

/* ============ Custom CDP Browser Settings ============ */
async function loadCDPConfig() {
  try {
    const res = await apiGet('/api/cdp-config');
    const c = res.cdpConfig || {};
    $('#cdp-browser-path').value = c.browserPath || '';
    $('#cdp-user-data').value = c.userDataDir || '';
    $('#cdp-port').value = c.port || 9224;
    $('#cdp-start-url').value = c.startUrl || 'https://rewards.bing.com/earn';
    $('#cdp-extra-args').value = c.extraArgs || '';
    const pb = $('#cdp-path-badge');
    pb.className = `path-badge ${res.pathExists ? 'ok' : 'err'}`;
    pb.textContent = res.pathExists ? '路径有效' : '文件不存在';

    const presets = res.candidates || [];
    $('#cdp-presets').innerHTML = presets.length
      ? presets.map(p => `<button type="button" class="preset-chip" data-path="${esc(p.path)}">${esc(p.name)}</button>`).join('')
      : '<span class="caption-line">未检测到常见浏览器，请手动填写路径</span>';
    $$('#cdp-presets .preset-chip').forEach(ch => {
      ch.onclick = () => {
        $('#cdp-browser-path').value = ch.dataset.path;
        $('#cdp-path-badge').textContent = '已填入，待保存校验';
        $('#cdp-path-badge').className = 'path-badge ok';
      };
    });
  } catch (e) { toast(`加载 CDP 配置失败: ${e.message}`, 'err'); }
}

$('#btn-save-cdp-cfg').onclick = async () => {
  const payload = {
    browserPath: $('#cdp-browser-path').value.trim(),
    userDataDir: $('#cdp-user-data').value.trim(),
    port: Number($('#cdp-port').value) || 9224,
    startUrl: $('#cdp-start-url').value.trim(),
    extraArgs: $('#cdp-extra-args').value.trim(),
  };
  try {
    const res = await apiPost('/api/cdp-config', payload);
    toast(res.message);
    $('#cdp-path-badge').className = 'path-badge ok';
    $('#cdp-path-badge').textContent = '路径有效';
    renderHealthBoxes(res.health, state.config?.secrets || state.overview?.secrets);
    refreshOverview();
  } catch (e) {
    $('#cdp-path-badge').className = 'path-badge err';
    $('#cdp-path-badge').textContent = '校验失败';
    toast(e.message, 'err');
  }
};

/* ============ Diagnostics ============ */
$('#btn-run-diag').onclick = async () => {
  const btn = $('#btn-run-diag');
  btn.disabled = true;
  btn.textContent = '探测中…';
  $('#region-probes').innerHTML = '<div class="empty-hint">并发探测 5 路出口与 IPv4/IPv6 延迟…</div>';
  $('#latency-probes').innerHTML = '';
  try {
    const res = await apiPost('/api/actions/diagnose-net');
    const list = res.results || [];
    const regions = list.filter(x => x.kind === 'region');
    const lats = list.filter(x => x.kind === 'latency');
    $('#region-probes').innerHTML = regions.map(p => `
      <div class="probe-card ${p.ok ? 'ok' : 'err'}">
        <div class="probe-name">${esc(p.name)}</div>
        <div><span class="probe-val">${esc(p.value || '--')}</span><span class="probe-ms">${p.ms} ms</span></div>
      </div>`).join('');
    const maxMs = Math.max(1000, ...lats.map(l => l.ms || 0));
    $('#latency-probes').innerHTML = lats.map(l => {
      const pct = Math.min(100, Math.round((l.ms / maxMs) * 100));
      return `<div class="lat-row">
        <div><span class="lat-name">${esc(l.name)}</span><span class="lat-fam">${esc(l.family)}</span></div>
        <div class="lat-bar-bg"><div class="lat-bar ${l.ok ? '' : 'err'}" style="width:${pct}%"></div></div>
        <div class="lat-ms">${l.ok ? `${l.ms} ms · ${esc(l.value)}` : `FAIL · ${l.ms} ms`}</div>
      </div>`;
    }).join('');
    renderHealthBoxes(res.health, state.config?.secrets || state.overview?.secrets);
    toast('网络探测完成');
  } catch (e) { toast(e.message, 'err'); }
  finally { btn.disabled = false; btn.textContent = '开始探测 · PROBE'; }
};

$('#btn-export-diag').onclick = () => window.open('/api/diagnostics/export', '_blank');

/* ============ Init ============ */
(async () => {
  await Promise.all([refreshOverview(), loadSeries()]);
  setInterval(refreshOverview, 10000);
  setInterval(() => { if (state.tab === 'overview') loadSeries(); }, 60000);
  window.addEventListener('resize', () => { if (state.tab === 'overview') loadSeries(); });
})();
