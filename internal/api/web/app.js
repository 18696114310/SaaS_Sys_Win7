/* SaaS_Sys_Win7 静态前端：纯 ES5 + XMLHttpRequest，兼容 Windows 7 上的 IE11 / 旧版 Chrome。
   结构：左侧分组菜单 + 顶部信息栏 + 分页面工作区。
   金额在接口层一律用「分」，界面按元显示；订单金额一律以服务端返回为准，前端只做预览。 */

var token = '';
var currentUser = null;
var currentTab = 'dashboard';

var state = { calDate: '', calAppts: [], cutoff: 0, cashTouched: false, cartKey: null, updateInfo: null, payMethod: 'cash', rechargePlan: 0 };
var cart = [];
var chosenMember = null;
var svcFilter = 0;
var refs = { members: null, services: null, tiers: null, staff: null, categories: null };

/* ==================== 基础工具 ==================== */

function byId(id) { return document.getElementById(id); }
function pad2(n) { n = String(n); return n.length < 2 ? '0' + n : n; }
function trim(s) { return String(s === null || typeof s === 'undefined' ? '' : s).replace(/^\s+|\s+$/g, ''); }

function esc(v) {
  if (v === null || typeof v === 'undefined') { return ''; }
  return String(v).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

function fmtMoney(cents) {
  var n = Number(cents || 0) / 100;
  var neg = n < 0;
  n = Math.abs(n);
  var s = n.toFixed(2).split('.');
  var ip = s[0].replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  return (neg ? '-' : '') + '¥' + ip + '.' + s[1];
}

function fmtNumber(v) { return String(Number(v || 0)); }

function ymd(d) { return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()); }
function todayStr() { return ymd(new Date()); }

/* 把输入框里的「2026-12-08 14:30」转成服务端要求的 RFC3339。 */
function toRFC3339(str) {
  var s = trim(str).replace(/\//g, '-').replace(/T/, ' ');
  var m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})[ ]+(\d{1,2}):(\d{1,2})/);
  if (!m) { return ''; }
  return m[1] + '-' + pad2(m[2]) + '-' + pad2(m[3]) + 'T' + pad2(m[4]) + ':' + pad2(m[5]) + ':00+08:00';
}

/* 从 RFC3339 取 HH:MM。 */
function hhmm(rfc) { var s = String(rfc || ''); return s.length >= 16 ? s.substring(11, 16) : ''; }
function dateOf(rfc) { var s = String(rfc || ''); return s.length >= 10 ? s.substring(0, 10) : ''; }
/* 界面上统一的时间格式：2026-12-08 14:30。不再把 RFC3339 原样丢给用户看。 */
function fmtDateTime(rfc) {
  var s = String(rfc || '');
  if (s.length < 16) { return s; }
  return dateOf(s) + ' ' + hhmm(s);
}
/* 明细表里省掉年份，列宽才够：12-08 19:38 */
function shortDateTime(rfc) {
  var s = fmtDateTime(rfc);
  return s.length > 11 ? s.substring(5) : s;
}
/* 带 Z 的 UTC 时间（如发布清单里的 published_at）转成本地时间显示。 */
function fmtISO(iso) {
  var s = String(iso || '');
  if (s === '') { return ''; }
  var d = new Date(s);
  if (isNaN(d.getTime())) { return s; }
  return ymd(d) + ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes());
}

/* 元字符串 → 分；非法返回 null。 */
function parseCents(str) {
  var s = trim(str).replace(/[¥,\s]/g, '');
  if (s === '') { return null; }
  if (!/^\d+(\.\d{0,2})?$/.test(s)) { return null; }
  return Math.round(Number(s) * 100);
}

/* 万分数折扣 → 8.8折 / 不打折 */
function discountLabel(bp) {
  var n = Number(bp || 10000);
  if (n >= 10000) { return '不打折'; }
  var d = n / 1000;
  var s = d.toFixed(1);
  if (s.length > 2 && s.substring(s.length - 2) === '.0') { s = s.substring(0, s.length - 2); }
  return s + '折';
}

function weekdayLabel(d) {
  return ['周日', '周一', '周二', '周三', '周四', '周五', '周六'][d.getDay()];
}
function prettyDate(str) {
  var m = String(str || '').match(/^(\d{4})-(\d{1,2})-(\d{1,2})/);
  if (!m) { return str; }
  var d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  return m[1] + '-' + pad2(m[2]) + '-' + pad2(m[3]) + ' ' + weekdayLabel(d);
}
function addDays(str, n) {
  var m = String(str).match(/^(\d{4})-(\d{1,2})-(\d{1,2})/);
  var d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  d.setDate(d.getDate() + n);
  return ymd(d);
}

/* ==================== 接口与登录 ==================== */

function api(path, method, data, ok, fail) {
  var xhr = new XMLHttpRequest();
  xhr.open(method || 'GET', path, true);
  xhr.setRequestHeader('Content-Type', 'application/json; charset=utf-8');
  if (token) { xhr.setRequestHeader('Authorization', 'Bearer ' + token); }
  xhr.onreadystatechange = function () {
    if (xhr.readyState !== 4) { return; }
    var res = null;
    try { res = JSON.parse(xhr.responseText); } catch (e) { res = { ok: false, error: '服务器响应无效' }; }
    if (xhr.status === 401 && path !== '/api/login') {
      token = '';
      currentUser = null;
      try { localStorage.removeItem('w7_token'); } catch (e2) {}
      showLogin('登录已过期，请重新登录');
      return;
    }
    if (xhr.status >= 200 && xhr.status < 300 && res && res.ok) {
      if (ok) { ok(res); }
    } else if (fail) {
      fail((res && res.error) ? res.error : ('HTTP ' + xhr.status));
    }
  };
  try { xhr.send(data ? JSON.stringify(data) : null); } catch (e3) { if (fail) { fail('请求发送失败: ' + e3.message); } }
}

/* 引用数据（会员/项目/等级/员工/分类）懒加载并缓存。 */
function ensure(name, cb) {
  if (refs[name]) { cb(refs[name]); return; }
  var urls = { members: '/api/members', services: '/api/services', tiers: '/api/tiers', staff: '/api/staff', categories: '/api/categories' };
  api(urls[name], 'GET', null, function (res) {
    refs[name] = res.items || [];
    cb(refs[name]);
  }, function (msg) {
    refs[name] = [];
    toast(msg, true);
    cb([]);
  });
}
function dropRef() { for (var i = 0; i < arguments.length; i++) { refs[arguments[i]] = null; } }

function hideBoot() {
  var b = byId('boot');
  if (b) { b.style.display = 'none'; }
}
function showLogin(msg) {
  hideBoot();
  byId('app').style.display = 'none';
  byId('login').style.display = 'block';
  byId('loginMsg').innerHTML = esc(msg || '');
}
function showApp() {
  hideBoot();
  byId('login').style.display = 'none';
  byId('app').style.display = 'block';
  var name = currentUser.display_name || currentUser.username || '';
  byId('who').innerHTML = esc(name) + ' · ' + esc(currentUser.role || '');
  byId('avatar').innerHTML = esc(String(name).substring(0, 1) || '管');
  buildNav();
  loadStatus();
  refreshChip();
  go('dashboard');
}

/* ==================== 菜单与路由 ==================== */

var NAV = [
  { group: '今日工作', items: [
    ['dashboard', '工作台'], ['appointments', '预约日历'], ['cashier', '开单收银'], ['serviceOrders', '服务单']
  ] },
  { group: '客户', items: [
    ['members', '会员管理'], ['tiers', '会员等级']
  ] },
  { group: '运营', items: [
    ['services', '服务项目'], ['staff', '员工管理']
  ] },
  { group: '数据', items: [
    ['orders', '订单记录'], ['payments', '收款记录'], ['refunds', '退款记录'], ['reports', '经营报表']
  ] },
  { group: '系统', items: [
    ['backup', '数据备份'], ['settings', '设置']
  ] }
];

function buildNav() {
  var html = '';
  for (var g = 0; g < NAV.length; g++) {
    html += '<div class="menu-group">' + esc(NAV[g].group) + '</div>';
    for (var i = 0; i < NAV[g].items.length; i++) {
      html += '<a class="menu-item" id="nav-' + NAV[g].items[i][0] + '" onclick="go(\'' + NAV[g].items[i][0] + '\')">' +
        esc(NAV[g].items[i][1]) + '</a>';
    }
  }
  byId('nav').innerHTML = html;
}

function crumbOf(tab) {
  for (var g = 0; g < NAV.length; g++) {
    for (var i = 0; i < NAV[g].items.length; i++) {
      if (NAV[g].items[i][0] === tab) { return NAV[g].group + ' / <b>' + esc(NAV[g].items[i][1]) + '</b>'; }
    }
  }
  return '<b>工作台</b>';
}

function go(tab) {
  currentTab = tab;
  // 每次切页都清掉引用数据缓存：会员/项目/员工改动后，别的页面不该看到旧列表。
  refs = { members: null, services: null, tiers: null, staff: null, categories: null };
  for (var g = 0; g < NAV.length; g++) {
    for (var i = 0; i < NAV[g].items.length; i++) {
      var el = byId('nav-' + NAV[g].items[i][0]);
      if (el) { el.className = 'menu-item' + (NAV[g].items[i][0] === tab ? ' active' : ''); }
    }
  }
  byId('crumb').innerHTML = crumbOf(tab);
  var renderers = {
    dashboard: renderDashboard, appointments: renderAppointments, cashier: renderCashier,
    serviceOrders: renderServiceOrders, members: renderMembers, tiers: renderTiers,
    services: renderServices, staff: renderStaff, orders: renderOrders,
    payments: renderPayments, refunds: renderRefunds, reports: renderReports,
    backup: renderBackup, settings: renderSettings
  };
  (renderers[tab] || renderDashboard)();
}

function reloadCurrent() { go(currentTab); }

function loadStatus() {
  api('/api/status', 'GET', null, function (res) {
    byId('version').innerHTML = 'v' + esc(res.version || '');
    state.cutoff = Number(res.business_day_cutoff || 0);
    byId('shopName').innerHTML = esc(res.shop_name || res.shop_id || '未配置');
    byId('bizDay').innerHTML = esc(bizDay());
    byId('footInfo').innerHTML = 'v' + esc(res.version || '') + ' · ' + esc(String(res.database || '').split('\\').pop() || '本地数据');
    var banner = byId('banner');
    if (res.degraded) {
      banner.style.display = 'block';
      banner.innerHTML = '数据库处于只读保护状态：完整性检查未通过。请勿继续营业，请联系维护人员从备份恢复。';
    } else {
      banner.style.display = 'none';
    }
  }, function (msg) {
    byId('banner').style.display = 'block';
    byId('banner').innerHTML = esc(msg);
  });
}

/* 营业日：早于切换点算前一天 */
function bizDay() {
  var d = new Date();
  if (d.getHours() < state.cutoff) { d = new Date(d.getTime() - 86400000); }
  return ymd(d);
}

function refreshChip() {
  api('/api/reports/daily?date=' + todayStr(), 'GET', null, function (res) {
    byId('chipPaid').innerHTML = fmtMoney(res.paid_cents);
  }, function () {});
}

/* ==================== 通用 UI ==================== */

var toastTimer = null;
function toast(msg, bad) {
  var el = byId('toast');
  if (!el) { return; }
  el.className = 'toast' + (bad ? ' toast-bad' : '');
  el.innerHTML = esc(msg);
  el.style.display = 'block';
  if (toastTimer) { clearTimeout(toastTimer); }
  toastTimer = setTimeout(function () { el.style.display = 'none'; }, 2800);
}

function openModal(title, body, foot) {
  byId('modalTitle').innerHTML = esc(title);
  byId('modalBody').innerHTML = body;
  byId('modalFoot').innerHTML = foot || '<button type="button" class="btn" onclick="closeModal()">关闭</button>';
  byId('modalMask').style.display = 'block';
}
function closeModal() {
  byId('modalMask').style.display = 'none';
  byId('modalBody').innerHTML = '';
}

/* 表格：cols = [[字段, 表头, 类型, 格式化函数], ...]，类型 money/num 右对齐。 */
function tableHtml(items, cols, actions, emptyText) {
  if (!items || items.length === 0) { return '<div class="empty">' + esc(emptyText || '暂无数据') + '</div>'; }
  var html = '<table><thead><tr>';
  for (var c = 0; c < cols.length; c++) {
    var cls = (cols[c][2] === 'money' || cols[c][2] === 'num') ? ' class="num"' : '';
    html += '<th' + cls + '>' + esc(cols[c][1]) + '</th>';
  }
  if (actions) { html += '<th class="act">操作</th>'; }
  html += '</tr></thead><tbody>';
  for (var i = 0; i < items.length; i++) {
    var row = items[i];
    html += '<tr>';
    for (var j = 0; j < cols.length; j++) {
      var col = cols[j];
      var cls2 = (col[2] === 'money' || col[2] === 'num') ? ' class="num"' : '';
      var text;
      if (typeof col[3] === 'function') { text = col[3](row[col[0]], row); }
      else if (col[2] === 'money') { text = fmtMoney(row[col[0]]); }
      else { text = esc(row[col[0]]); }
      html += '<td' + cls2 + '>' + text + '</td>';
    }
    if (actions) { html += '<td class="act">' + actions(row) + '</td>'; }
    html += '</tr>';
  }
  return html + '</tbody></table>';
}

function statusTag(s) {
  var map = {
    booked: ['tag-blue', '已预约'], checked_in: ['tag-orange', '已签到'], in_service: ['tag-purple', '服务中'],
    pending_payment: ['tag-red', '待付款'], completed: ['tag-green', '服务完成'],
    cancelled: ['tag-gray', '已取消'], paid: ['tag-green', '已付款'],
    open: ['tag-orange', '待收款'], partial: ['tag-blue', '部分收款'],
    refunded: ['tag-red', '已退款'], partial_refund: ['tag-red', '部分退款'],
    pending: ['tag-orange', '待开始'], done: ['tag-green', '已完成']
  };
  var m = map[s] || ['tag-gray', s || '-'];
  return '<span class="tag ' + m[0] + '">' + esc(m[1]) + '</span>';
}

/* ==================== 工作台 ==================== */

function renderDashboard() {
  var html = '<div class="page-head"><span class="page-title">今日工作台</span>' +
    '<span class="page-desc">' + esc(prettyDate(todayStr())) + '</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="go(\'cashier\')">开单收银</button>' +
    '<button type="button" class="btn" onclick="openNewAppt()">新建预约</button></div></div>';
  html += '<div class="cards" id="kpiCards">' + kpiCard('今日收款', '—', '') + kpiCard('今日退款', '—', '') +
    kpiCard('订单数', '—', '') + kpiCard('净收入', '—', '') + '</div>';
  html += '<div class="grid2"><div class="col wide">' +
    '<div class="panel" id="dashApptPanel"><div class="panel-head"><span class="panel-title">今日预约</span>' +
    '<a class="more" onclick="go(\'appointments\')">查看日历</a></div>' +
    '<div class="timeline" id="dashAppts">加载中…</div></div>' +
    '</div><div class="col narrow" id="dashRight">' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">快捷操作</span></div>' +
    '<div class="panel-body"><div class="quick">' +
    quickItem('开单', '收银台', 'go(\'cashier\')') + quickItem('预约', '新建预约', 'openNewAppt()') +
    '</div><div style="height:8px"></div><div class="quick">' +
    quickItem('会员', '登记建档', 'openMemberModal()') + quickItem('备份', '立即备份', 'quickBackup()') +
    '</div></div></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">今日员工业绩</span></div>' +
    '<div class="rank" id="dashStaff">加载中…</div></div>' +
    '</div></div>';
  html += '<div class="panel"><div class="panel-head"><span class="panel-title">最近订单</span>' +
    '<a class="more" onclick="go(\'orders\')">全部订单</a></div>' +
    '<div class="panel-body tight" id="dashOrders">加载中…</div></div>';
  byId('content').innerHTML = html;

  loadDashKpi();
  loadDashAppts();
  loadDashOrders();
  // 数据回来之后再量一次，兜住字体/换行导致的细微高度变化。
  setTimeout(syncDashLayout, 150);
}

/* 今日预约面板高度对齐右侧栏：拿右侧两块的底边减掉左侧面板顶边，
   再扣掉面板标题栏(46)和上下内边距(16)，剩下的给列表自己滚。
   窗口变化、数据先后返回都会重新量一次。 */
function syncDashLayout() {
  var panel = byId('dashApptPanel'), list = byId('dashAppts'), right = byId('dashRight');
  if (!panel || !list || !right) { return; }
  if (!right.getBoundingClientRect) { return; }
  // 量右侧最后一块面板的底边：表格列自身的高度含子元素的下外边距，
  // 直接用列底边会多算 14px，所以取最后一个子元素的边框底。
  var last = right.lastElementChild || right.lastChild;
  var pr = panel.getBoundingClientRect();
  var rb = (last && last.getBoundingClientRect ? last.getBoundingClientRect().bottom : right.getBoundingClientRect().bottom);
  // .timeline 是 border-box，自身内边距已经算在高度里，这里只扣面板的 2px 边框 + 46px 标题栏。
  var h = Math.round(rb - pr.top - 48);
  if (h < 200) { h = 200; }
  list.style.height = h + 'px';
}

window.onresize = function () { if (currentTab === 'dashboard') { syncDashLayout(); } };

function kpiCard(label, value, foot) {
  return '<div class="cell"><div class="card"><div class="card-label">' + esc(label) + '</div>' +
    '<div class="card-value">' + value + '</div><div class="card-foot">' + esc(foot || '') + '</div></div></div>';
}
function quickItem(tag, label, onclick) {
  return '<div class="cell"><a class="quick-item" onclick="' + onclick + '"><b>' + esc(tag) + '</b>' + esc(label) + '</a></div>';
}

function loadDashKpi() {
  api('/api/reports/daily?date=' + todayStr(), 'GET', null, function (res) {
    var avg = res.order_count > 0 ? Math.round(res.paid_cents / res.order_count) : 0;
    var html = kpiCard('今日收款', fmtMoney(res.paid_cents), '含现金 / 刷卡 / 其他线下') +
      kpiCard('今日退款', fmtMoney(res.refund_cents), '已办退款合计') +
      kpiCard('订单数', esc(fmtNumber(res.order_count)), '今日开单笔数') +
      kpiCard('净收入', fmtMoney(res.net_cents), '客单价 ' + fmtMoney(avg));
    byId('kpiCards').innerHTML = html;
    renderStaffRank(res.staff_stats || []);
    syncDashLayout();
  }, function (msg) {
    byId('kpiCards').innerHTML = '<div class="cell"><div class="card"><div class="card-label">数据读取失败</div>' +
      '<div class="card-value" style="font-size:14px">' + esc(msg) + '</div></div></div>';
  });
}

/* 今日员工业绩排行：按金额占比画条。 */
function renderStaffRank(stats) {
  var box = byId('dashStaff');
  if (!box) { return; }
  if (!stats.length) { box.innerHTML = '<div class="empty">今天还没有业绩</div>'; return; }
  var max = 0, i;
  for (i = 0; i < stats.length; i++) { if (Number(stats[i].amount_cents || 0) > max) { max = Number(stats[i].amount_cents); } }
  var html = '';
  for (i = 0; i < stats.length; i++) {
    var pct = max > 0 ? Math.round(Number(stats[i].amount_cents || 0) * 100 / max) : 0;
    html += '<div class="rank-item">' +
      '<span class="rank-no' + (i === 0 ? ' top' : '') + '">' + (i + 1) + '</span>' +
      '<span class="rank-val">' + fmtMoney(stats[i].amount_cents) + '</span>' +
      '<div class="rank-name">' + esc(stats[i].staff_name || '未关联员工') + ' · ' + esc(stats[i].order_count) + ' 单</div>' +
      '<div class="rank-bar"><i style="width:' + pct + '%"></i></div></div>';
  }
  box.innerHTML = html;
}

function loadDashAppts() {
  api('/api/appointments?date=' + todayStr(), 'GET', null, function (res) {
    var items = res.items || [];
    // 存一份给 openApptModal 用：工作台上点开预约和日历里点开走同一个弹窗。
    state.calAppts = items;
    if (!items.length) {
      byId('dashAppts').innerHTML = '<div class="empty">今天还没有预约</div>';
      syncDashLayout();
      return;
    }
    var html = '';
    for (var i = 0; i < items.length; i++) {
      var a = items[i];
      var ops = apptOps(a);
      html += '<div class="tl-item">' +
        '<div class="tl-time">' + esc(hhmm(a.start_at)) + '</div>' +
        '<div class="tl-info" onclick="openApptModal(' + a.id + ')">' +
        '<div class="tl-name">' + esc(a.member_name || '散客') + ' · ' + esc(a.service_name || '未选项目') + '</div>' +
        '<div class="tl-meta">' + esc(hhmm(a.start_at) + '-' + hhmm(a.end_at)) + ' · 技师 ' + esc(a.staff_name || '-') + '</div></div>' +
        '<div class="tl-right">' + statusTag(a.status) + ops + '</div></div>';
    }
    byId('dashAppts').innerHTML = html;
    syncDashLayout();
  }, function (msg) {
    byId('dashAppts').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function loadDashOrders() {
  api('/api/orders', 'GET', null, function (res) {
    var items = (res.items || []).slice(0, 8);
    byId('dashOrders').innerHTML = tableHtml(items, [
      ['order_no', '单号'], ['member_name', '会员', null, function (v) { return esc(v || '散客'); }],
      ['total_cents', '应收', 'money'], ['paid_cents', '已收', 'money'],
      ['status', '状态', null, function (v) { return statusTag(v); }],
      ['created_at', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
    ], function (row) { return '<a class="link-op" onclick="orderDetail(' + row.id + ')">详情</a>'; });
  }, function (msg) {
    byId('dashOrders').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function quickBackup() {
  api('/api/backup', 'POST', {}, function (res) {
    toast('备份完成：' + res.backup);
  }, function (msg) { toast(msg, true); });
}

/* ==================== 开单收银 ==================== */

function renderCashier() {
  var html = '<div class="page-head"><span class="page-title">开单收银</span>' +
    '<span class="page-desc">选项目 → 确认会员 → 收款，金额以服务端计算为准</span></div>';
  html += '<div id="pendingBar"></div>';
  html += '<div class="cashier">' +
    '<div class="col items"><div class="panel"><div class="panel-head"><span class="panel-title">服务项目</span>' +
    '<span class="hint">点击加入订单</span></div><div class="cat-tabs" id="catTabs"></div>' +
    '<div class="svc-list" id="svcList">加载中…</div></div></div>' +
    '<div class="col cart"><div class="panel"><div class="panel-head"><span class="panel-title">订单明细</span>' +
    '<a class="more" onclick="clearCart()">清空</a></div>' +
    '<div class="mp-box"><input type="text" id="memberSearch" placeholder="搜索会员姓名或手机号（留空为散客）" onkeyup="onMemberSearch()" onfocus="onMemberSearch()">' +
    '<div id="mpChosen"></div><div class="mp-list" id="mpList" style="display:none"></div></div>' +
    '<div class="cart-list" id="cartList"></div><div class="cart-foot" id="cartFoot"></div></div></div>' +
    '<div class="col pay"><div class="panel"><div class="panel-head"><span class="panel-title">结算</span></div>' +
    '<div class="pay-box">' +
    '<div class="pay-due"><span>应收金额</span><b id="payDue">¥0.00</b></div>' +
    '<div class="pay-line">原价<b id="paySub">¥0.00</b></div>' +
    '<div class="pay-line">会员优惠<b class="green" id="payDisc">-¥0.00</b></div>' +
    '<div class="f-row" style="margin-top:12px"><label>实收金额（元）</label><input type="text" id="payCash" value="" onkeyup="onCashInput()"></div>' +
    '<div class="pay-line">找零<b id="payChange">¥0.00</b></div>' +
    '<div class="f-row"><label>服务员工（记进他名下，算他的业绩）</label><select id="staffSel"></select></div>' +
    '<div class="f-row"><label>收款方式</label><select id="payMethodSel">' +
    '<option value="cash">现金</option><option value="card">刷卡</option><option value="other">其他线下</option>' +
    '<option value="balance">会员卡余额（不够的部分补现金）</option></select></div>' +
    '<button type="button" class="btn btn-primary btn-lg" id="payBtn" onclick="submitOrder()">开单并收款</button>' +
    '<div id="payMsg" class="msg"></div>' +
    '</div></div></div></div>';
  byId('content').innerHTML = html;

  loadPendingOrders();
  ensure('categories', function () { renderCatTabs(); });
  ensure('services', function () { renderSvcList(); });
  ensure('members', function () {});
  ensure('staff', function (staff) { renderStaffSel(staff); });
  renderCart();
}

/* 开单时的服务员工下拉：店长/前台代客开单也能把业绩记到具体技师头上，
   效果和该员工自己登录开单一样（服务单挂在他名下）。 */
function renderStaffSel(list) {
  var box = byId('staffSel');
  if (!box) { return; }
  var html = '<option value="0">不指定（记到「未关联员工」）</option>';
  for (var i = 0; i < list.length; i++) {
    html += '<option value="' + list[i].id + '">' + esc(list[i].name) + '（' + esc(roleName(list[i].role)) + '）</option>';
  }
  var keep = box.value;
  box.innerHTML = html;
  if (keep) { box.value = keep; }
}

function renderCatTabs() {
  var cats = refs.categories || [];
  var html = '<span class="cat-tab' + (svcFilter === 0 ? ' active' : '') + '" onclick="setCat(0)">全部</span>';
  for (var i = 0; i < cats.length; i++) {
    html += '<span class="cat-tab' + (svcFilter === cats[i].id ? ' active' : '') + '" onclick="setCat(' + cats[i].id + ')">' + esc(cats[i].name) + '</span>';
  }
  var box = byId('catTabs');
  if (box) { box.innerHTML = html; }
}

function setCat(id) {
  svcFilter = id;
  renderCatTabs();
  renderSvcList();
}

function renderSvcList() {
  var list = refs.services || [];
  var box = byId('svcList');
  if (!box) { return; }
  var html = '', shown = 0;
  for (var i = 0; i < list.length; i++) {
    var s = list[i];
    if (svcFilter && Number(s.category_id) !== svcFilter) { continue; }
    shown++;
    html += '<div class="svc" onclick="addToCart(' + s.id + ')">' +
      '<div class="svc-name">' + esc(s.name) + '</div>' +
      '<div class="svc-meta">' + esc(s.category_name || '未分类') + ' · ' + esc(s.duration_min) + ' 分钟</div>' +
      '<div class="svc-price">' + fmtMoney(s.price_cents) + '</div></div>';
  }
  box.innerHTML = shown ? html : '<div class="empty">该分类下暂无服务项目</div>';
}

function svcById(id) {
  var list = refs.services || [];
  for (var i = 0; i < list.length; i++) { if (Number(list[i].id) === Number(id)) { return list[i]; } }
  return null;
}

function addToCart(id) {
  var s = svcById(id);
  if (!s) { return; }
  for (var i = 0; i < cart.length; i++) {
    if (cart[i].id === s.id) { cart[i].qty++; cartKeyReset(); renderCart(); return; }
  }
  cart.push({ id: s.id, name: s.name, price: Number(s.price_cents), qty: 1 });
  cartKeyReset();
  renderCart();
}

function cartStep(id, delta) {
  for (var i = 0; i < cart.length; i++) {
    if (cart[i].id === id) {
      cart[i].qty += delta;
      if (cart[i].qty <= 0) { cart.splice(i, 1); }
      break;
    }
  }
  cartKeyReset();
  renderCart();
}

function cartKeyReset() { state.cartKey = null; }

function clearCart(silent) {
  cart = [];
  chosenMember = null;
  state.cartKey = null;
  state.cashTouched = false;
  if (byId('memberSearch')) { byId('memberSearch').value = ''; }
  if (byId('mpList')) { byId('mpList').style.display = 'none'; }
  renderCart();
  if (!silent && byId('payMsg')) { byId('payMsg').innerHTML = ''; }
}

function discountBp() {
  if (chosenMember && chosenMember.discount_bp) { return Number(chosenMember.discount_bp); }
  return 10000;
}

/* 与服务端算法一致：每行 floor(单价×数量×折扣万分比/10000) 再求和。 */
function cartTotals() {
  var bp = discountBp(), sub = 0, total = 0;
  for (var i = 0; i < cart.length; i++) {
    var line = cart[i].price * cart[i].qty;
    sub += line;
    total += Math.floor(line * bp / 10000);
  }
  return { sub: sub, total: total, disc: sub - total };
}

function renderCart() {
  var box = byId('cartList');
  if (!box) { return; }
  var html = '';
  if (!cart.length) {
    html = '<div class="empty">还没有选择项目<br>点击左侧项目加入订单</div>';
  } else {
    for (var i = 0; i < cart.length; i++) {
      var it = cart[i];
      html += '<div class="cart-line">' +
        '<div class="qty"><span class="qbtn" onclick="cartStep(' + it.id + ',-1)">−</span>' +
        '<b>' + esc(it.qty) + '</b><span class="qbtn" onclick="cartStep(' + it.id + ',1)">+</span></div>' +
        '<div class="nm">' + esc(it.name) + '</div>' +
        '<div class="pr">' + fmtMoney(it.price) + ' × ' + esc(it.qty) + ' = ' + fmtMoney(it.price * it.qty) + '</div></div>';
    }
  }
  box.innerHTML = html;

  var t = cartTotals();
  var foot = byId('cartFoot');
  if (foot) {
    foot.innerHTML = '<div class="row"><span>项目原价</span><b>' + fmtMoney(t.sub) + '</b></div>' +
      '<div class="row"><span>会员折扣</span><b>' + esc(chosenMember ? (chosenMember.name + ' ' + discountLabel(discountBp())) : '散客不打折') + '</b></div>' +
      (chosenMember ? '<div class="row"><span>卡内余额</span><b class="' + (Number(chosenMember.balance_cents || 0) > 0 ? 'green' : '') + '">' +
        fmtMoney(chosenMember.balance_cents || 0) + '</b></div>' : '') +
      '<div class="row total"><span>预计应收</span><b>' + fmtMoney(t.total) + '</b></div>';
  }
  updatePay();
}

function onMemberSearch() {
  var input = byId('memberSearch');
  var listBox = byId('mpList');
  if (!input || !listBox) { return; }
  var kw = trim(input.value);
  var list = refs.members || [];
  var hit = '';
  var n = 0;
  for (var i = 0; i < list.length && n < 8; i++) {
    var m = list[i];
    var okKw = !kw || String(m.name || '').indexOf(kw) >= 0 || String(m.phone || '').indexOf(kw) >= 0;
    if (!okKw) { continue; }
    n++;
    hit += '<div class="mp-opt" onclick="chooseMember(' + m.id + ')">' + esc(m.name) +
      ' <span class="meta">' + esc(m.phone || '无手机号') + ' · ' + esc(m.tier_name || '普通会员') + ' ' + esc(discountLabel(m.discount_bp)) + '</span></div>';
  }
  listBox.innerHTML = hit || '<div class="mp-opt meta">没有匹配的会员</div>';
  listBox.style.display = 'block';
}

function chooseMember(id) {
  var list = refs.members || [];
  for (var i = 0; i < list.length; i++) {
    if (Number(list[i].id) === Number(id)) { chosenMember = list[i]; break; }
  }
  if (byId('mpList')) { byId('mpList').style.display = 'none'; }
  if (byId('memberSearch')) { byId('memberSearch').value = ''; }
  var box = byId('mpChosen');
  if (box) {
    box.innerHTML = chosenMember
      ? '<div class="mp-chosen">会员：' + esc(chosenMember.name) + ' · ' + esc(chosenMember.phone || '无手机号') +
        ' · ' + esc(chosenMember.tier_name || '普通会员') + ' ' + esc(discountLabel(chosenMember.discount_bp)) +
        ' · 余额 <b>' + fmtMoney(chosenMember.balance_cents || 0) + '</b>' +
        '<span class="x" onclick="clearMember()">×</span></div>'
      : '';
  }
  state.cashTouched = false;
  renderCart();
}

function clearMember() {
  chosenMember = null;
  var box = byId('mpChosen');
  if (box) { box.innerHTML = ''; }
  state.cashTouched = false;
  renderCart();
}

function onCashInput() {
  state.cashTouched = true;
  updatePay();
}

function updatePay() {
  var dueBox = byId('payDue');
  if (!dueBox) { return; }
  var t = cartTotals();
  dueBox.innerHTML = fmtMoney(t.total);
  byId('paySub').innerHTML = fmtMoney(t.sub);
  byId('payDisc').innerHTML = '-' + fmtMoney(t.disc);
  var cashEl = byId('payCash');
  if (!state.cashTouched || trim(cashEl.value) === '') {
    cashEl.value = (t.total / 100).toFixed(2);
  }
  var cash = parseCents(cashEl.value);
  byId('payChange').innerHTML = (cash === null || cash < t.total) ? '¥0.00' : fmtMoney(cash - t.total);
}

function payMsg(text, ok) {
  var el = byId('payMsg');
  if (el) { el.innerHTML = '<span class="' + (ok ? 'ok' : 'bad') + '">' + esc(text) + '</span>'; }
}

function submitOrder() {
  if (!cart.length) { payMsg('请先在左侧选择服务项目'); return; }
  var t = cartTotals();
  var cash = parseCents(byId('payCash').value);
  if (cash === null) { payMsg('实收金额格式不正确，例如 128 或 128.50'); return; }
  if (cash < t.total) { payMsg('实收金额少于应收 ' + fmtMoney(t.total) + '，请核对'); return; }

  var btn = byId('payBtn');
  btn.disabled = true;
  payMsg('正在开单…', true);

  var items = [];
  for (var i = 0; i < cart.length; i++) { items.push({ service_item_id: cart[i].id, qty: cart[i].qty }); }
  if (!state.cartKey) {
    state.cartKey = 'web-' + new Date().getTime() + '-' + Math.floor(Math.random() * 1000000);
  }
  var payload = {
    items: items,
    member_id: chosenMember ? chosenMember.id : 0,
    staff_id: (byId('staffSel') ? Number(byId('staffSel').value) : 0) || 0,
    idempotency_key: state.cartKey
  };
  var method = byId('payMethodSel').value;
  // 余额支付：先用卡内余额抵，不够的部分收现金（一单多笔收款）。
  var useBalance = 0;
  if (method === 'balance') {
    if (!chosenMember) { payMsg('用余额收款要先选会员'); return; }
    var bal = Number(chosenMember.balance_cents || 0);
    if (bal <= 0) { payMsg('该会员卡内余额为 0，请改用其他收款方式'); return; }
    useBalance = bal;
  }

  api('/api/orders', 'POST', payload, function (res) {
    var total = Number(res.total_cents || 0);
    var balUsed = Math.min(useBalance, total);
    var restDue = total - balUsed;
    if (cash < restDue) {
      btn.disabled = false;
      payMsg('服务端应收 ' + fmtMoney(total) + '，其中余额可抵 ' + fmtMoney(balUsed) +
        '，还需收现金 ' + fmtMoney(restDue) + '，请核对金额（订单已生成，可到「收款」里补收）');
      return;
    }
    var finish = function () {
      btn.disabled = false;
      showReceipt(res.order_no || ('#' + res.id), total, cash, cash - restDue, balUsed);
      clearCart(true);
      refreshChip();
      dropRef('members');
    };
    var payCashPart = function () {
      if (restDue <= 0) { finish(); return; }
      api('/api/payments', 'POST', {
        order_id: res.id, amount_cents: restDue, method: (useBalance > 0 ? 'cash' : method),
        idempotency_key: 'pay2-' + state.cartKey
      }, finish, function (msg) {
        btn.disabled = false;
        payMsg('订单已创建、余额已扣，但现金部分登记失败：' + msg + '。请到「收款」里补收 ' + fmtMoney(restDue));
      });
    };
    if (balUsed > 0) {
      api('/api/payments', 'POST', {
        order_id: res.id, amount_cents: balUsed, method: 'balance',
        idempotency_key: 'pay1-' + state.cartKey
      }, payCashPart, function (msg) {
        btn.disabled = false;
        payMsg('订单已创建，但余额扣款失败：' + msg + '。请到「收款」里改收现金。');
      });
    } else {
      payCashPart();
    }
  }, function (msg) {
    btn.disabled = false;
    payMsg('开单失败：' + msg);
  });
}

function showReceipt(orderNo, total, cash, change, balUsed) {
  var body = '<div class="kv"><span>单号</span><b>' + esc(orderNo) + '</b></div>' +
    '<div class="kv"><span>应收</span><b>' + fmtMoney(total) + '</b></div>' +
    (balUsed > 0 ? '<div class="kv"><span>余额支付</span><b>' + fmtMoney(balUsed) + '</b></div>' : '') +
    '<div class="kv"><span>实收现金</span><b>' + fmtMoney(total - (balUsed || 0)) + '</b></div>' +
    '<div class="kv"><span>找零</span><b>' + fmtMoney(change) + '</b></div>' +
    '<p style="margin-top:14px" class="ok">收款完成，可以接待下一位顾客。</p>';
  openModal('收款完成', body, '<button type="button" class="btn" onclick="closeModal();go(\'dashboard\')">回工作台</button>' +
    '<button type="button" class="btn btn-primary" onclick="closeModal()">继续开单</button>');
}

/* ==================== 预约日历 ==================== */

/* ---------- 新建预约 ---------- */
/* 半小时一档的起始时间下拉，09:00 - 21:00，够日常排班用；
   需要更细的时间就在备注里写清楚，不必为了 15 分钟一档把列表拉得很长。 */
var APPT_TIMES = (function () {
  var a = [], m;
  for (m = 9 * 60; m <= 21 * 60; m += 30) { a.push(pad2(Math.floor(m / 60)) + ':' + pad2(m % 60)); }
  return a;
})();
var apptKey = '';

function openNewAppt(staffId, timeStr, memberId) {
  ensure('staff', function (staff) {
    if (!staff.length) { toast('还没有员工，请先到「员工管理」添加技师', true); return; }
    ensure('services', function (services) {
      if (!services.length) { toast('还没有服务项目，请先到「服务项目」添加', true); return; }
      ensure('members', function (members) {
        var i, so = '', mo = '<option value="0">散客（不建档）</option>', to = '';
        for (i = 0; i < services.length; i++) {
          so += '<option value="' + services[i].id + '">' + esc(services[i].name) + ' · ' + esc(services[i].duration_min) + ' 分钟 · ' + fmtMoney(services[i].price_cents) + '</option>';
        }
        for (i = 0; i < staff.length; i++) {
          to += '<option value="' + staff[i].id + '"' + (Number(staff[i].id) === Number(staffId) ? ' selected' : '') + '>' +
            esc(staff[i].name) + '（' + esc(roleName(staff[i].role)) + '）</option>';
        }
        for (i = 0; i < members.length; i++) {
          mo += '<option value="' + members[i].id + '"' + (Number(members[i].id) === Number(memberId) ? ' selected' : '') + '>' +
            esc(members[i].name) + ' · ' + esc(members[i].phone || '无手机号') + '</option>';
        }
        var day = state.calDate || todayStr();
        if (currentTab === 'dashboard') { day = todayStr(); }
        var pick = timeStr || '10:00';
        // 点的是列表外的时段（比如某天 08:30 的格子），就把它临时塞进下拉，
        // 否则 select 会悄悄回落到第一项，时间对不上。
        var opts = APPT_TIMES;
        if (timeStr && !new RegExp('(^|,)' + timeStr + '(,|$)').test(APPT_TIMES.join(','))) {
          opts = [timeStr].concat(APPT_TIMES);
        }
        var sel = '';
        for (i = 0; i < opts.length; i++) {
          sel += '<option value="' + opts[i] + '"' + (opts[i] === pick ? ' selected' : '') + '>' + opts[i] + '</option>';
        }
        var body = '<div class="f-row"><label>会员</label><select id="naMember">' + mo + '</select></div>' +
          '<div class="f-row"><label>服务项目</label><select id="naService">' + so + '</select></div>' +
          '<div class="f-row"><label>服务员工（决定这次预约记谁的业绩）</label><select id="naStaff">' + to + '</select></div>' +
          '<div class="f-2"><div class="c l"><div class="f-row"><label>日期</label>' +
          '<input type="text" id="naDate" value="' + esc(day) + '" placeholder="2026-12-08"></div></div>' +
          '<div class="c"><div class="f-row"><label>开始时间</label><select id="naTime">' + sel + '</select></div></div></div>' +
          '<div class="f-row"><label>备注</label><input type="text" id="naNotes" placeholder="例如：老客，只要修边"></div>' +
          '<div class="tip">时长按服务项目自动算，结束时间由服务端生成。同一技师同一时段已有预约会直接拦下来，并告诉你撞了哪一单。</div>' +
          '<div id="naMsg" class="msg"></div>';
        apptKey = 'appt-' + new Date().getTime() + '-' + Math.floor(Math.random() * 1000000);
        openModal('新建预约', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
          '<button type="button" class="btn btn-primary" id="naBtn" onclick="saveAppt()">建预约</button>');
      });
    });
  });
}

function saveAppt() {
  var day = trim(byId('naDate').value).replace(/\//g, '-').replace(/\./g, '-');
  if (!/^\d{4}-\d{1,2}-\d{1,2}$/.test(day)) {
    byId('naMsg').innerHTML = '<span class="bad">日期要写成 2026-12-08 这种格式</span>';
    return;
  }
  var start = toRFC3339(day + ' ' + byId('naTime').value);
  if (!start) {
    byId('naMsg').innerHTML = '<span class="bad">开始时间格式不对</span>';
    return;
  }
  var btn = byId('naBtn');
  btn.disabled = true;
  byId('naMsg').innerHTML = '<span class="ok">正在建预约…</span>';
  api('/api/appointments', 'POST', {
    member_id: Number(byId('naMember').value) || 0,
    staff_id: Number(byId('naStaff').value) || 0,
    service_item_id: Number(byId('naService').value) || 0,
    start_at: start,
    notes: trim(byId('naNotes').value),
    idempotency_key: apptKey
  }, function () {
    closeModal();
    toast('预约已建好');
    state.calDate = day;
    refreshApptViews();
  }, function (msg) {
    btn.disabled = false;
    byId('naMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

var CAL_COLORS = [
  { bg: '#eff6ff', bd: '#1677ff' }, { bg: '#f5f3ff', bd: '#7c3aed' }, { bg: '#ecfdf5', bd: '#16a34a' },
  { bg: '#fff7ed', bd: '#ea580c' }, { bg: '#fdf2f8', bd: '#db2777' }, { bg: '#f0fdfa', bd: '#0d9488' }
];

function renderAppointments() {
  if (!state.calDate) { state.calDate = todayStr(); }
  var html = '<div class="page-head"><span class="page-title">预约日历</span>' +
    '<span class="page-desc">按技师看当天排班，点击空白时段可直接建预约</span>' +
    '<div class="actions"><button type="button" class="btn" onclick="calShift(-1)">前一天</button>' +
    '<button type="button" class="btn" onclick="calToday()">今天</button>' +
    '<button type="button" class="btn" onclick="calShift(1)">后一天</button>' +
    '<button type="button" class="btn btn-primary" onclick="openNewAppt()">新建预约</button></div></div>';
  html += '<div class="panel"><div class="panel-head"><span class="panel-title" id="calTitle"></span>' +
    '<span class="hint" id="calCount"></span></div>' +
    '<div class="cal-wrap" id="calWrap">加载中…</div><div class="cal-legend" id="calLegend"></div></div>';
  byId('content').innerHTML = html;
  loadCalendar();
}

function calShift(n) { state.calDate = addDays(state.calDate, n); loadCalendar(); }
function calToday() { state.calDate = todayStr(); loadCalendar(); }

function loadCalendar() {
  var title = byId('calTitle');
  if (title) { title.innerHTML = esc(prettyDate(state.calDate)); }
  api('/api/appointments?date=' + state.calDate, 'GET', null, function (res) {
    state.calAppts = res.items || [];
    ensure('staff', function (staff) { drawCalendar(staff, state.calAppts); });
  }, function (msg) {
    var box = byId('calWrap');
    if (box) { box.innerHTML = '<div class="empty">' + esc(msg) + '</div>'; }
  });
}

function drawCalendar(staff, appts) {
  var box = byId('calWrap');
  if (!box) { return; }
  if (!staff || !staff.length) {
    box.innerHTML = '<div class="empty">还没有员工，请先到「员工管理」添加技师</div>';
    return;
  }
  if (byId('calCount')) { byId('calCount').innerHTML = appts.length + ' 个预约'; }

  var startMin = 9 * 60, endMin = 21 * 60;
  var i, a, sMin, eMin, h;
  for (i = 0; i < appts.length; i++) {
    a = appts[i];
    sMin = Number(hhmm(a.start_at).substring(0, 2)) * 60 + Number(hhmm(a.start_at).substring(3, 5));
    eMin = Number(hhmm(a.end_at).substring(0, 2)) * 60 + Number(hhmm(a.end_at).substring(3, 5));
    if (isNaN(sMin)) { continue; }
    if (sMin < startMin) { startMin = Math.floor(sMin / 60) * 60; }
    if (eMin > endMin) { endMin = Math.ceil(eMin / 60) * 60; }
  }
  if (startMin < 0) { startMin = 0; }
  var slots = Math.max(1, (endMin - startMin) / 30);

  var idx = {}, grid = [];
  for (i = 0; i < staff.length; i++) {
    idx[String(staff[i].id)] = i;
    grid.push(new Array(slots));
    for (h = 0; h < slots; h++) { grid[i][h] = null; }
  }

  for (i = 0; i < appts.length; i++) {
    a = appts[i];
    var si = idx[String(a.staff_id)];
    if (typeof si === 'undefined') { continue; }
    sMin = Number(hhmm(a.start_at).substring(0, 2)) * 60 + Number(hhmm(a.start_at).substring(3, 5));
    eMin = Number(hhmm(a.end_at).substring(0, 2)) * 60 + Number(hhmm(a.end_at).substring(3, 5));
    if (isNaN(sMin) || isNaN(eMin)) { continue; }
    var from = Math.floor((sMin - startMin) / 30);
    var to = Math.ceil((eMin - startMin) / 30);
    if (from < 0) { from = 0; }
    if (to > slots) { to = slots; }
    var span = to - from;
    if (span < 1) { span = 1; }
    if (grid[si][from]) { continue; }
    grid[si][from] = { ev: a, span: span };
    for (h = 1; h < span; h++) { if (from + h < slots) { grid[si][from + h] = 'skip'; } }
  }

  var html = '<table class="cal"><thead><tr><th style="width:56px">时间</th>';
  for (i = 0; i < staff.length; i++) {
    html += '<th class="staff">' + esc(staff[i].name) + '<span>' + esc(roleName(staff[i].role)) + '</span></th>';
  }
  html += '</tr></thead><tbody>';

  for (var r = 0; r < slots; r++) {
    var mins = startMin + r * 30;
    html += '<tr><td class="t">' + pad2(Math.floor(mins / 60)) + ':' + pad2(mins % 60) + '</td>';
    for (i = 0; i < staff.length; i++) {
      var cell = grid[i][r];
      if (cell === 'skip') { continue; }
      if (cell) {
        var c = APP_STATUS_COLORS[cell.ev.status] || CAL_COLORS[i % CAL_COLORS.length];
        var money = '';
        if (cell.ev.status === 'pending_payment' && Number(cell.ev.total_cents) > 0) {
          money = '<span class="amt">' + fmtMoney(Number(cell.ev.total_cents) - Number(cell.ev.paid_cents || 0)) + '</span>';
        }
        html += '<td rowspan="' + cell.span + '">' +
          '<div class="cal-ev" style="background:' + c.bg + ';border-left-color:' + c.bd + '" onclick="openApptModal(' + cell.ev.id + ')">' +
          '<div class="t">' + money + esc(hhmm(cell.ev.start_at) + ' ' + (cell.ev.member_name || '散客')) + '</div>' +
          '<div class="m">' + esc((cell.ev.service_name || '') + ' · ' + appStatusText(cell.ev.status)) + '</div>' +
          '</div></td>';
        continue;
      }
      var tm = pad2(Math.floor(mins / 60)) + ':' + pad2(mins % 60);
      html += '<td class="slot" onclick="openNewAppt(' + staff[i].id + ',\'' + tm + '\')"></td>';
    }
    html += '</tr>';
  }
  html += '</tbody></table>';
  box.innerHTML = html;

  var lg = '<i style="background:#1677ff"></i>已预约<i style="background:#f59e0b"></i>已签到' +
    '<i style="background:#7c3aed"></i>服务中<i style="background:#dc2626"></i>待付款' +
    '<i style="background:#16a34a"></i>已付款<i style="background:#9ca3af"></i>已取消' +
    '<span style="float:right">点色块看详情并推进一步，点空白时段新建预约</span>';
  if (byId('calLegend')) { byId('calLegend').innerHTML = lg; }
}

function roleName(r) {
  var m = { stylist: '发型师', front_desk: '前台', cashier: '收银员', admin: '店长' };
  return m[r] || (r || '员工');
}

var APP_STATUS_COLORS = {
  booked: { bg: '#f5f9ff', bd: '#1677ff' },
  checked_in: { bg: '#fffdf5', bd: '#f59e0b' },
  in_service: { bg: '#faf8ff', bd: '#7c3aed' },
  pending_payment: { bg: '#fff7f7', bd: '#dc2626' },
  paid: { bg: '#f6fdf9', bd: '#16a34a' },
  cancelled: { bg: '#f7f7f8', bd: '#9ca3af' }
};
var APP_STEPS = [['已预约', 'booked'], ['已签到', 'checked_in'], ['服务中', 'in_service'], ['待付款', 'pending_payment'], ['已付款', 'paid']];

function apptOps(a) {
  var ops = '';
  if (a.status === 'booked') {
    ops += '<button type="button" class="btn btn-sm" onclick="apptAction(' + a.id + ',\'checkin\')">签到</button>';
  } else if (a.status === 'checked_in') {
    ops += '<button type="button" class="btn btn-sm" onclick="apptAction(' + a.id + ',\'start\')">开始</button>';
  } else if (a.status === 'in_service') {
    ops += '<button type="button" class="btn btn-sm btn-primary" onclick="apptAction(' + a.id + ',\'complete\')">完成</button>';
  } else if (a.status === 'pending_payment' && a.sales_order_id) {
    ops += '<button type="button" class="btn btn-sm btn-primary" onclick="openPayFor(' + a.sales_order_id + ')">收款</button>';
  }
  return ops;
}

function appStatusText(st) {
  var m = { booked: '已预约', checked_in: '已签到', in_service: '服务中', pending_payment: '待付款',
    paid: '已付款', completed: '服务完成', cancelled: '已取消' };
  return m[st] || st || '-';
}
function appStatusRank(st) {
  for (var i = 0; i < APP_STEPS.length; i++) { if (APP_STEPS[i][1] === st) { return i; } }
  return st === 'completed' ? 3 : -1;
}
function apptStepsHtml(st) {
  var cur = appStatusRank(st);
  var html = '<div class="steps">';
  for (var i = 0; i < APP_STEPS.length; i++) {
    var cls = 'step';
    if (cur >= 0 && i < cur) { cls += ' done'; }
    if (cur >= 0 && i === cur) { cls += ' cur'; }
    html += '<div class="' + cls + '"><i></i><b>' + APP_STEPS[i][0] + '</b></div>';
  }
  return html + '</div>';
}

function openApptModal(id) {
  var a = null;
  for (var i = 0; i < state.calAppts.length; i++) {
    if (Number(state.calAppts[i].id) === Number(id)) { a = state.calAppts[i]; break; }
  }
  if (!a) { return; }
  var total = Number(a.total_cents || 0), paid = Number(a.paid_cents || 0), due = total - paid;
  var body = '<div class="kv"><span>会员</span><b>' + esc(a.member_name || '散客') + '</b></div>' +
    '<div class="kv"><span>项目</span><b>' + esc(a.service_name || '-') + '</b></div>' +
    '<div class="kv"><span>技师</span><b>' + esc(a.staff_name || '-') + '</b></div>' +
    '<div class="kv"><span>时间</span><b>' + esc(hhmm(a.start_at) + ' - ' + hhmm(a.end_at)) + '</b></div>';
  if (a.status === 'cancelled') {
    body += '<div class="kv"><span>状态</span><b>' + statusTag(a.status) + '</b></div>';
  } else {
    body += apptStepsHtml(a.status);
    if (total > 0) {
      body += '<div class="money-box"><div class="money-line">应收<b>' + fmtMoney(total) + '</b></div>' +
        (paid > 0 ? '<div class="money-line">已收<b class="green">' + fmtMoney(paid) + '</b></div>' : '') +
        '<div class="money-total">待收<b>' + fmtMoney(due) + '</b></div></div>';
    }
  }
  if (a.notes) { body += '<div class="kv"><span>备注</span><b>' + esc(a.notes) + '</b></div>'; }

  var foot = '';
  if (a.status === 'booked') { foot += '<button type="button" class="btn btn-primary" onclick="apptAction(' + a.id + ',\'checkin\')">签到</button>'; }
  if (a.status === 'checked_in') { foot += '<button type="button" class="btn btn-primary" onclick="apptAction(' + a.id + ',\'start\')">开始服务</button>'; }
  if (a.status === 'in_service') { foot += '<button type="button" class="btn btn-primary" onclick="apptAction(' + a.id + ',\'complete\')">完成并结算</button>'; }
  if (a.status === 'pending_payment' && a.sales_order_id) {
    foot += '<button type="button" class="btn btn-primary" onclick="openPayFor(' + a.sales_order_id + ')">收款 ' + fmtMoney(due) + '</button>';
  }
  if (a.status !== 'cancelled' && a.status !== 'paid') {
    foot += '<button type="button" class="btn btn-danger" onclick="apptAction(' + a.id + ',\'cancel\')">取消预约</button>';
  }
  foot += '<button type="button" class="btn" onclick="closeModal()">关闭</button>';
  openModal('预约详情', body, foot);
}

function apptAction(id, action) {
  if (action === 'cancel' && !window.confirm('确定取消这个预约？取消后需要重新建单。')) { return; }
  api('/api/appointments/' + id, 'POST', { action: action }, function (res) {
    if (action === 'complete') {
      if (res.sales_order_id) { openPayFor(res.sales_order_id); } else { closeModal(); refreshApptViews(); }
      return;
    }
    closeModal();
    var txt = { checkin: '已签到', start: '已开始服务', cancel: '预约已取消' };
    toast(txt[action] || '已更新');
    refreshApptViews();
  }, function (msg) { toast(msg, true); });
}

function refreshApptViews() {
  if (currentTab === 'appointments') { loadCalendar(); }
  else if (currentTab === 'dashboard') { go('dashboard'); }
  else if (currentTab === 'cashier') { go('cashier'); }
  else { reloadCurrent(); }
  refreshChip();
}

/* ---------- 收款弹窗：预约完成、待收队列、日历都走这里 ---------- */
function openPayFor(orderId) {
  if (!orderId) { toast('没有可收款的订单', true); return; }
  api('/api/orders/' + orderId, 'GET', null, function (res) {
    var o = res.order || {};
    var items = res.items || [];
    var total = Number(o.total_cents || 0), paid = Number(o.paid_cents || 0), due = total - paid;
    if (due <= 0) { closeModal(); toast('该单已结清'); refreshApptViews(); return; }
    var balAvail = Number(o.member_balance || 0);
    var opts = '<div class="pay-opt"><div class="on" data-m="cash" onclick="pickPay(this)">现金</div></div>' +
      '<div class="pay-opt"><div data-m="card" onclick="pickPay(this)">刷卡</div></div>' +
      '<div class="pay-opt"><div data-m="other" onclick="pickPay(this)">其他线下</div></div>';
    if (Number(o.member_id || 0) > 0 && balAvail > 0) {
      opts += '<div class="pay-opt"><div data-m="balance" onclick="pickPay(this)">余额 ' + fmtMoney(balAvail) + '</div></div>';
    }
    var body = '<div class="pay-line">单号<b>' + esc(o.order_no || orderId) + '</b></div>' +
      '<div class="pay-line">会员<b>' + esc(o.member_name || '散客') + '</b></div>';
    for (var i = 0; i < items.length; i++) {
      body += '<div class="pay-line">' + esc(items[i].name_snapshot || '项目') + ' × ' + esc(items[i].qty) +
        '<b>' + fmtMoney(items[i].amount_cents) + '</b></div>';
    }
    body += '<div class="money-box"><div class="money-line">原价<b>' + fmtMoney(o.subtotal_cents) + '</b></div>' +
      '<div class="money-line">会员优惠<b class="green">-' + fmtMoney(o.discount_cents) + '</b></div>' +
      (paid > 0 ? '<div class="money-line">已收<b class="green">' + fmtMoney(paid) + '</b></div>' : '') +
      '<div class="money-total">待收<b>' + fmtMoney(due) + '</b></div></div>' +
      '<div class="f-row" style="margin-bottom:6px"><label>收款方式</label></div>' +
      '<div class="pay-opts" id="payOpts">' + opts + '</div>' +
      '<div class="tip">收了就变「已付款」，计入技师业绩和今日日结；不点收款直接关掉，这单留在「待收款」里，跨天也能收。' +
      (balAvail > 0 ? '选「余额」时先扣卡内余额，不够的部分再单独收现金。' : '') + '</div>';
    var foot = '<button type="button" class="btn" onclick="closeModal()">挂账，稍后收</button>' +
      '<button type="button" class="btn btn-primary" onclick="submitPay(' + orderId + ',' + due + ',' + balAvail + ')">确认收款 ' + fmtMoney(due) + '</button>';
    openModal('收款', body, foot);
  }, function (msg) { toast(msg, true); });
}

function pickPay(el) {
  var box = byId('payOpts');
  if (!box) { return; }
  var all = box.getElementsByTagName('div');
  for (var i = 0; i < all.length; i++) {
    if (all[i].parentNode && all[i].parentNode.className === 'pay-opt') { all[i].className = ''; }
  }
  el.className = 'on';
  state.payMethod = el.getAttribute('data-m') || 'cash';
}

function submitPay(orderId, amount, balanceAvail) {
  var method = state.payMethod || 'cash';
  var pay = amount;
  if (method === 'balance') {
    pay = Math.min(amount, Number(balanceAvail || 0));
    if (pay <= 0) { toast('该会员余额为 0，请改用其他收款方式', true); return; }
  }
  api('/api/payments', 'POST', { order_id: orderId, amount_cents: pay, method: method }, function () {
    closeModal();
    if (pay < amount) {
      toast('已用余额扣 ' + fmtMoney(pay) + '，还差 ' + fmtMoney(amount - pay) + ' 需另收现金');
    } else {
      toast('收款成功 ' + fmtMoney(pay));
    }
    refreshApptViews();
    loadPendingOrders();
    dropRef('members');
  }, function (msg) { toast(msg, true); });
}

/* ---------- 收银台待收款队列 ---------- */
function loadPendingOrders() {
  var box = byId('pendingBar');
  if (!box) { return; }
  api('/api/orders/pending', 'GET', null, function (res) {
    var list = res.items || [];
    if (!list.length) { box.innerHTML = ''; return; }
    var sum = 0, rows = '';
    for (var i = 0; i < list.length; i++) {
      var o = list[i];
      var due = Number(o.total_cents || 0) - Number(o.paid_cents || 0);
      sum += due;
      rows += '<div class="pending-item"><div class="who">' + esc(o.member_name || '散客') +
        '<span>' + esc(o.staff_name || '未关联技师') + '</span></div>' +
        '<div class="desc">' + esc(o.service_name || '服务项目') + '<em>' + esc(fmtDateTime(o.created_at)) + ' 开单</em></div>' +
        '<button type="button" class="btn btn-sm btn-primary" onclick="openPayFor(' + o.id + ')">收款</button>' +
        '<span class="amt">' + fmtMoney(due) + '</span></div>';
    }
    box.innerHTML = '<div class="pending-bar"><div class="pending-head"><b>待收款 ' + list.length + ' 单</b>' +
      '<span class="amt">' + fmtMoney(sum) + '</span>' +
      '<span class="hint">服务完成未收款，先收哪单都行</span></div>' + rows + '</div>';
  }, function () { box.innerHTML = ''; });
}

/* ==================== 会员 ==================== */

function renderMembers() {
  var html = '<div class="page-head"><span class="page-title">会员管理</span>' +
    '<span class="page-desc">会员到店报手机号即可查询</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="openMemberModal()">新增会员</button></div></div>';
  html += '<div class="panel"><div class="panel-head"><span class="panel-title">会员档案</span>' +
    '<span class="hint"><input type="text" id="memberKw" placeholder="筛选姓名或手机号" onkeyup="loadMembers()" style="height:26px;line-height:24px;padding:0 8px;border:1px solid #d1d5db;border-radius:4px;width:170px;font-size:12px"></span></div>' +
    '<div class="panel-body tight" id="memberList">加载中…</div></div>';
  byId('content').innerHTML = html;
  loadMembers();
}

function loadMembers() {
  ensure('members', function () {
    var kw = trim(byId('memberKw') ? byId('memberKw').value : '');
    var list = refs.members || [];
    var rows = [];
    for (var i = 0; i < list.length; i++) {
      var m = list[i];
      if (kw && String(m.name || '').indexOf(kw) < 0 && String(m.phone || '').indexOf(kw) < 0) { continue; }
      rows.push(m);
    }
    var box = byId('memberList');
    if (!box) { return; }
    box.innerHTML = tableHtml(rows, [
      ['name', '姓名', null, function (v) { return '<b>' + esc(v) + '</b>'; }],
      ['phone', '手机号', null, function (v) { return esc(v || '-'); }],
      ['tier_name', '等级', null, function (v) { return '<span class="tag tag-blue">' + esc(v || '普通会员') + '</span>'; }],
      ['balance_cents', '余额', 'num', function (v) {
        var n = Number(v || 0);
        return '<b' + (n > 0 ? ' class="green"' : '') + '>' + fmtMoney(n) + '</b>';
      }],
      ['discount_bp', '折扣', null, function (v) { return esc(discountLabel(v)); }],
      ['created_at', '建档时间', null, function (v) { return esc(dateOf(v)); }]
    ], function (row) {
      return '<a class="link-op" onclick="cashierForMember(' + row.id + ')">开单</a>' +
        '<a class="link-op" onclick="openRechargeModal(' + row.id + ')">充值</a>' +
        '<a class="link-op" onclick="openMemberBalance(' + row.id + ')">明细</a>' +
        '<a class="link-op" onclick="openNewApptForMember(' + row.id + ')">预约</a>';
    }, '没有符合条件的会员');
  });
}

function openMemberModal() {
  ensure('tiers', function (tiers) {
    var opts = '';
    for (var i = 0; i < tiers.length; i++) {
      opts += '<option value="' + tiers[i].id + '">' + esc(tiers[i].name) + '（' + esc(discountLabel(tiers[i].discount_bp)) + '）</option>';
    }
    var body = '<div class="f-row"><label>姓名</label><input type="text" id="mbName" placeholder="顾客称呼"></div>' +
      '<div class="f-row"><label>手机号</label><input type="text" id="mbPhone" placeholder="用于到店查询，可留空"></div>' +
      '<div class="f-row"><label>会员等级</label><select id="mbTier">' + (opts || '<option value="1">普通会员</option>') + '</select></div>' +
      '<div class="f-row"><label>备注</label><input type="text" id="mbNotes" placeholder="例如：偏好短发，不喜欢推销"></div>' +
      '<div id="mbMsg" class="msg"></div>';
    openModal('新增会员', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
      '<button type="button" class="btn btn-primary" onclick="saveMember()">保存</button>');
  });
}

function saveMember() {
  var name = trim(byId('mbName').value);
  if (!name) { byId('mbMsg').innerHTML = '<span class="bad">会员姓名不能为空</span>'; return; }
  api('/api/members', 'POST', {
    name: name, phone: trim(byId('mbPhone').value),
    tier_id: Number(byId('mbTier').value) || 1, notes: trim(byId('mbNotes').value)
  }, function () {
    dropRef('members');
    closeModal();
    toast('会员已建档');
    if (currentTab === 'members') { loadMembers(); } else { renderDashboard(); }
  }, function (msg) { byId('mbMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

/* ==================== 会员储值（预充值） ==================== */

/* 充值弹窗：选店里配好的档位，或手填金额；赠送金额由档位带出，也可以手填。 */
function openRechargeModal(memberId) {
  api('/api/members/' + memberId + '/balance', 'GET', null, function (res) {
    api('/api/recharge-plans', 'GET', null, function (p) {
      var plans = p.items || [];
      state.rechargePlan = 0;
      var btns = '';
      for (var i = 0; i < plans.length; i++) {
        var pl = plans[i];
        btns += '<div class="plan-opt" data-id="' + pl.id + '" data-paid="' + pl.paid_cents + '" data-credit="' + pl.credit_cents +
          '" onclick="pickPlan(this)"><b>' + esc(pl.name) + '</b><span>收 ' + fmtMoney(pl.paid_cents) +
          ' / 到账 ' + fmtMoney(pl.credit_cents) + '</span></div>';
      }
      var body = '<div class="money-box"><div class="money-line">会员<b>' + esc(res.member_name || '') +
        '</b></div><div class="money-line">当前余额<b class="green">' + fmtMoney(res.balance_cents || 0) + '</b></div></div>' +
        (btns ? '<div class="plan-list">' + btns + '</div>' : '<div class="tip">店里还没有充值档位，可直接手填金额，或到「设置 → 充值档位」添加。</div>') +
        '<div class="f-row"><label>实收金额（元）</label><input type="text" id="rcPaid" placeholder="例如 1000" onkeyup="onRechargeInput()"></div>' +
        '<div class="f-row"><label>赠送金额（元，可留空）</label><input type="text" id="rcGift" placeholder="例如 200" onkeyup="onRechargeInput()"></div>' +
        '<div class="f-row"><label>收款方式</label><select id="rcMethod">' +
        '<option value="cash">现金</option><option value="card">刷卡</option><option value="wechat">微信</option>' +
        '<option value="alipay">支付宝</option><option value="other">其他</option></select></div>' +
        '<div class="tip" id="rcPreview">到账金额 = 实收 + 赠送，充值金额进余额但不能退现金。</div>' +
        '<div id="rcMsg" class="msg"></div>';
      openModal('会员充值', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
        '<button type="button" class="btn btn-primary" onclick="submitRecharge(' + memberId + ')">确认充值</button>');
    }, function (msg) { toast(msg, true); });
  }, function (msg) { toast(msg, true); });
}

function pickPlan(el) {
  var box = el.parentNode.getElementsByTagName('div');
  for (var i = 0; i < box.length; i++) { box[i].className = 'plan-opt'; }
  el.className = 'plan-opt on';
  state.rechargePlan = Number(el.getAttribute('data-id')) || 0;
  var paid = Number(el.getAttribute('data-paid')) || 0;
  var credit = Number(el.getAttribute('data-credit')) || 0;
  byId('rcPaid').value = (paid / 100).toFixed(2);
  byId('rcGift').value = ((credit - paid) / 100).toFixed(2);
  previewRecharge();
}

/* 手改金额就视为不用档位，档位选中状态一并取消，避免和档位规则打架。 */
function onRechargeInput() {
  state.rechargePlan = 0;
  var list = document.getElementById('rcPaid');
  if (!list) { return; }
  var opts = document.getElementsByTagName('div');
  for (var i = 0; i < opts.length; i++) {
    if (opts[i].className === 'plan-opt on') { opts[i].className = 'plan-opt'; }
  }
  previewRecharge();
}

function previewRecharge() {  var el = byId('rcPreview');
  if (!el) { return; }
  var paid = parseCents(byId('rcPaid').value);
  var gift = parseCents(byId('rcGift').value);
  if (paid === null) { el.innerHTML = '实收金额格式不正确，例如 1000 或 1000.50'; return; }
  var total = paid + (gift || 0);
  el.innerHTML = '本次收现金 <b>' + fmtMoney(paid) + '</b>，到账 <b class="green">' + fmtMoney(total) + '</b>' +
    (gift > 0 ? '，其中赠送 ' + fmtMoney(gift) : '');
}

function submitRecharge(memberId) {
  var paid = parseCents(byId('rcPaid').value);
  var gift = parseCents(byId('rcGift').value) || 0;
  if (paid === null || paid <= 0) {
    byId('rcMsg').innerHTML = '<span class="bad">请填写实收金额，例如 1000</span>';
    return;
  }
  var payload = { member_id: memberId, method: byId('rcMethod').value, idempotency_key: 'rc-' + new Date().getTime() + '-' + Math.floor(Math.random() * 1000000) };
  if (state.rechargePlan > 0) {
    payload.plan_id = state.rechargePlan;
  } else {
    payload.paid_cents = paid;
    payload.gift_cents = gift;
  }
  var btn = byId('rcMsg');
  btn.innerHTML = '<span class="ok">正在提交…</span>';
  api('/api/recharges', 'POST', payload, function (res) {
    closeModal();
    dropRef('members');
    if (chosenMember && Number(chosenMember.id) === Number(memberId)) {
      chosenMember.balance_cents = res.balance_cents;
    }
    toast('充值成功，到账 ' + fmtMoney(res.credit_cents));
    if (currentTab === 'members') { loadMembers(); }
  }, function (msg) { btn.innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

/* 余额明细：充了多少、花了多少、退了多少，一条一条摆出来。 */
function openMemberBalance(memberId) {
  api('/api/members/' + memberId + '/balance', 'GET', null, function (res) {
    var kindName = { recharge: '充值', consume: '余额消费', refund: '退款退回', adjust: '手工调账' };
    var rows = res.items || [];
    var html = '<div class="money-box"><div class="money-line">会员<b>' + esc(res.member_name || '') + '</b></div>' +
      '<div class="money-total">当前余额<b>' + fmtMoney(res.balance_cents || 0) + '</b></div></div>';
    if (!rows.length) {
      html += '<div class="empty">还没有余额变动记录</div>';
    } else {
      html += '<table class="bal-tx"><thead><tr><th>时间</th><th>类型</th><th class="num">变动</th><th>单号 / 说明</th></tr></thead><tbody>';
      for (var i = 0; i < rows.length; i++) {
        var r = rows[i];
        var amt = Number(r.change_cents || 0);
        var ref = String(r.ref || '');
        if (ref.length > 16) { ref = ref.substring(0, 16) + '…'; }
        html += '<tr><td>' + esc(shortDateTime(r.at)) + '</td>' +
          '<td>' + esc(kindName[r.kind] || r.kind) + '</td>' +
          '<td class="num"><b class="' + (amt >= 0 ? 'green' : '') + '">' + (amt >= 0 ? '+' : '-') + fmtMoney(Math.abs(amt)) + '</b></td>' +
          '<td class="ref">' + esc(ref) + (r.reason ? ' · ' + esc(r.reason) : '') +
          (r.kind === 'recharge' ? ' · 收 ' + fmtMoney(r.paid_cents) + ' 送 ' + fmtMoney(r.gift_cents) : '') + '</td></tr>';
      }
      html += '</tbody></table>';
    }
    openModal('余额明细', html, '<button type="button" class="btn" onclick="closeModal()">关闭</button>' +
      '<button type="button" class="btn btn-primary" onclick="closeModal();openRechargeModal(' + memberId + ')">充值</button>');
  }, function (msg) { toast(msg, true); });
}

/* 充值档位管理（设置页）：店长自己定"充多少送多少"。 */
function loadPlans() {
  var box = byId('planList');
  if (!box) { return; }
  api('/api/recharge-plans', 'GET', null, function (res) {
    var rows = res.items || [];
    if (!rows.length) { box.innerHTML = '<div class="empty">还没有充值档位，点右上角「新增档位」添加</div>'; return; }
    var html = '<table><thead><tr><th>档位</th><th class="num">实收</th><th class="num">到账</th><th class="num">赠送</th><th class="act">操作</th></tr></thead><tbody>';
    for (var i = 0; i < rows.length; i++) {
      var p = rows[i];
      html += '<tr><td><b>' + esc(p.name) + '</b></td>' +
        '<td class="num">' + fmtMoney(p.paid_cents) + '</td>' +
        '<td class="num">' + fmtMoney(p.credit_cents) + '</td>' +
        '<td class="num green">' + fmtMoney(p.credit_cents - p.paid_cents) + '</td>' +
        '<td class="act"><a class="link-op" onclick="openPlanModal(' + p.id + ')">修改</a>' +
        '<a class="link-op" onclick="disablePlan(' + p.id + ')">停用</a></td></tr>';
    }
    box.innerHTML = html + '</tbody></table>';
  }, function (msg) { box.innerHTML = '<div class="empty">' + esc(msg) + '</div>'; });
}

/* 传 0 表示新增；传编号时从列表里取回该档位再填表，避免把名称拼进 onclick 造成引号问题。 */
function openPlanModal(id) {
  if (!id) { renderPlanForm(null); return; }
  api('/api/recharge-plans', 'GET', null, function (res) {
    var list = res.items || [], hit = null;
    for (var i = 0; i < list.length; i++) {
      if (Number(list[i].id) === Number(id)) { hit = list[i]; break; }
    }
    renderPlanForm(hit);
  }, function (msg) { toast(msg, true); });
}

function renderPlanForm(p) {
  var id = p ? p.id : 0;
  var body = '<div class="f-row"><label>档位名称</label><input type="text" id="plName" value="' +
    esc(p ? p.name : '') + '" placeholder="例如 充1000送200"></div>' +
    '<div class="f-row"><label>实收金额（元）</label><input type="text" id="plPaid" value="' +
    (p ? (p.paid_cents / 100).toFixed(2) : '') + '" placeholder="1000"></div>' +
    '<div class="f-row"><label>到账金额（元）</label><input type="text" id="plCredit" value="' +
    (p ? (p.credit_cents / 100).toFixed(2) : '') + '" placeholder="1200（等于实收表示不赠送）"></div>' +
    '<div class="tip">到账金额大于实收的部分就是赠送，赠送的钱能消费但不能退现金。</div>' +
    '<div id="plMsg" class="msg"></div>';
  openModal(id ? '修改充值档位' : '新增充值档位', body,
    '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="savePlan(' + id + ')">保存</button>');
}

function savePlan(id) {
  var payload = {
    name: trim(byId('plName').value),
    paid_cents: parseCents(byId('plPaid').value),
    credit_cents: parseCents(byId('plCredit').value)
  };
  if (!payload.name) { byId('plMsg').innerHTML = '<span class="bad">档位名称必填</span>'; return; }
  if (payload.paid_cents === null || payload.paid_cents <= 0) { byId('plMsg').innerHTML = '<span class="bad">实收金额必须大于 0</span>'; return; }
  if (payload.credit_cents === null || payload.credit_cents < payload.paid_cents) {
    byId('plMsg').innerHTML = '<span class="bad">到账金额不能小于实收金额</span>';
    return;
  }
  var url = id ? '/api/recharge-plans/' + id : '/api/recharge-plans';
  api(url, 'POST', payload, function () {
    closeModal();
    toast('档位已保存');
    loadPlans();
  }, function (msg) { byId('plMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function disablePlan(id) {
  if (!confirm('停用这个档位？已经充过的记录不受影响。')) { return; }
  api('/api/recharge-plans/' + id, 'POST', { action: 'disable' }, function () {
    toast('档位已停用');
    loadPlans();
  }, function (msg) { toast(msg, true); });
}

function cashierForMember(id) {
  clearCart(true);
  chosenMember = null;
  go('cashier');
  ensure('members', function () { chooseMember(id); });
}

function openNewApptForMember(id) {
  openNewAppt(0, '', id);
}

/* ==================== 会员等级 ==================== */

function renderTiers() {
  var html = '<div class="page-head"><span class="page-title">会员等级</span>' +
    '<span class="page-desc">等级决定会员折扣，折扣在开单时由服务端自动应用</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="openTierModal()">新增等级</button></div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="tierList">加载中…</div></div>';
  byId('content').innerHTML = html;
  dropRef('tiers');
  ensure('tiers', function (tiers) {
    var box = byId('tierList');
    if (!box) { return; }
    box.innerHTML = tableHtml(tiers, [
      ['id', 'ID', 'num'],
      ['name', '等级名称', null, function (v) { return '<b>' + esc(v) + '</b>'; }],
      ['discount_bp', '折扣', null, function (v) { return esc(discountLabel(v)) + ' <span class="tag tag-gray">' + esc(v) + '</span>'; }],
      ['active', '状态', null, function (v) { return Number(v) ? '<span class="tag tag-green">启用</span>' : '<span class="tag tag-gray">停用</span>'; }]
    ]);
  });
}

function openTierModal() {
  var body = '<div class="f-row"><label>等级名称</label><input type="text" id="trName" placeholder="例如：金卡会员"></div>' +
    '<div class="f-row"><label>折扣（如 8.8 表示 8.8 折，10 表示不打折）</label><input type="text" id="trDiscount" value="9.5"></div>' +
    '<div class="tip" style="font-size:11px;color:#9ca3af">折扣范围 1.0 - 10.0，保存后按万分比写入服务端。</div>' +
    '<div id="trMsg" class="msg"></div>';
  openModal('新增会员等级', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="saveTier()">保存</button>');
}

function saveTier() {
  var name = trim(byId('trName').value);
  var d = Number(trim(byId('trDiscount').value));
  if (!name) { byId('trMsg').innerHTML = '<span class="bad">等级名称不能为空</span>'; return; }
  if (!(d >= 1 && d <= 10)) { byId('trMsg').innerHTML = '<span class="bad">折扣需在 1.0 - 10.0 之间</span>'; return; }
  var bp = Math.round(d * 1000);
  api('/api/tiers', 'POST', { name: name, discount_bp: bp }, function () {
    dropRef('tiers', 'members');
    closeModal();
    toast('等级已创建');
    renderTiers();
  }, function (msg) { byId('trMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

/* ==================== 员工 ==================== */

function renderStaff() {
  var html = '<div class="page-head"><span class="page-title">员工管理</span>' +
    '<span class="page-desc">预约日历按员工分列排班</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="openStaffModal()">新增员工</button></div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="staffList">加载中…</div></div>';
  byId('content').innerHTML = html;
  dropRef('staff');
  ensure('staff', function (staff) {
    var box = byId('staffList');
    if (!box) { return; }
    box.innerHTML = tableHtml(staff, [
      ['name', '姓名', null, function (v) { return '<b>' + esc(v) + '</b>'; }],
      ['phone', '手机号', null, function (v) { return esc(v || '-'); }],
      ['role', '岗位', null, function (v) { return '<span class="tag tag-blue">' + esc(roleName(v)) + '</span>'; }],
      ['skills', '技能/擅长', null, function (v) { return esc(v || '-'); }],
      ['active', '状态', null, function (v) { return Number(v) ? '<span class="tag tag-green">在职</span>' : '<span class="tag tag-gray">已停用</span>'; }]
    ], function (row) {
      return '<a class="link-op danger" onclick="deactivateStaff(' + row.id + ')">停用</a>';
    });
  });
}

function openStaffModal() {
  var body = '<div class="f-row"><label>姓名</label><input type="text" id="sfName"></div>' +
    '<div class="f-2"><div class="c l"><div class="f-row"><label>手机号</label><input type="text" id="sfPhone"></div></div>' +
    '<div class="c"><div class="f-row"><label>岗位</label><select id="sfRole">' +
    '<option value="stylist">发型师</option><option value="front_desk">前台</option>' +
    '<option value="cashier">收银员</option><option value="admin">店长</option></select></div></div></div>' +
    '<div class="f-row"><label>技能/擅长</label><input type="text" id="sfSkills" placeholder="例如：剪发、烫染"></div>' +
    '<div id="sfMsg" class="msg"></div>';
  openModal('新增员工', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="saveStaff()">保存</button>');
}

function saveStaff() {
  var name = trim(byId('sfName').value);
  if (!name) { byId('sfMsg').innerHTML = '<span class="bad">员工姓名不能为空</span>'; return; }
  api('/api/staff', 'POST', {
    name: name, phone: trim(byId('sfPhone').value),
    role: byId('sfRole').value, skills: trim(byId('sfSkills').value)
  }, function () {
    dropRef('staff');
    closeModal();
    toast('员工已添加');
    renderStaff();
  }, function (msg) { byId('sfMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function deactivateStaff(id) {
  if (!confirm('确认停用该员工？停用后不会出现在排班和预约里。')) { return; }
  api('/api/staff/' + id, 'DELETE', null, function () {
    dropRef('staff');
    toast('已停用');
    renderStaff();
  }, function (msg) { toast(msg, true); });
}

/* ==================== 服务项目 ==================== */

function renderServices() {
  var html = '<div class="page-head"><span class="page-title">服务项目</span>' +
    '<span class="page-desc">价格按「分」存储，界面按元填写</span>' +
    '<div class="actions"><button type="button" class="btn" onclick="openCatModal()">新增分类</button>' +
    '<button type="button" class="btn btn-primary" onclick="openServiceModal()">新增项目</button></div></div>';
  html += '<div class="panel"><div class="panel-head"><span class="panel-title">项目分类</span></div>' +
    '<div class="panel-body" id="catBox">加载中…</div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="serviceList">加载中…</div></div>';
  byId('content').innerHTML = html;
  dropRef('services', 'categories');
  ensure('categories', function (cats) {
    var html2 = '';
    for (var i = 0; i < cats.length; i++) {
      html2 += '<span class="tag tag-blue" style="margin:0 8px 6px 0;padding:3px 10px;font-size:12px">' + esc(cats[i].name) + '</span>';
    }
    var box = byId('catBox');
    if (box) { box.innerHTML = html2 || '<span class="empty" style="padding:0">还没有分类，先新增一个分类</span>'; }
  });
  ensure('services', function (services) {
    var box = byId('serviceList');
    if (!box) { return; }
    box.innerHTML = tableHtml(services, [
      ['name', '项目名称', null, function (v) { return '<b>' + esc(v) + '</b>'; }],
      ['category_name', '分类', null, function (v) { return '<span class="tag tag-gray">' + esc(v || '未分类') + '</span>'; }],
      ['duration_min', '时长', 'num', function (v) { return esc(v) + ' 分钟'; }],
      ['price_cents', '价格', 'money']
    ], function (row) {
      return '<a class="link-op danger" onclick="deactivateService(' + row.id + ')">停用</a>';
    });
  });
}

function openCatModal() {
  var body = '<div class="f-row"><label>分类名称</label><input type="text" id="catName" placeholder="例如：剪发 / 烫染 / 护理"></div>' +
    '<div id="catMsg" class="msg"></div>';
  openModal('新增项目分类', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="saveCat()">保存</button>');
}

function saveCat() {
  var name = trim(byId('catName').value);
  if (!name) { byId('catMsg').innerHTML = '<span class="bad">分类名称不能为空</span>'; return; }
  api('/api/categories', 'POST', { name: name }, function () {
    dropRef('categories');
    closeModal();
    toast('分类已创建');
    renderServices();
  }, function (msg) { byId('catMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function openServiceModal() {
  ensure('categories', function (cats) {
    var opts = '';
    for (var i = 0; i < cats.length; i++) {
      opts += '<option value="' + cats[i].id + '">' + esc(cats[i].name) + '</option>';
    }
    var body = '<div class="f-row"><label>项目名称</label><input type="text" id="svName" placeholder="例如：男士剪发"></div>' +
      '<div class="f-row"><label>分类</label><select id="svCat">' + (opts || '<option value="">请先新增分类</option>') + '</select></div>' +
      '<div class="f-2"><div class="c l"><div class="f-row"><label>时长（分钟）</label><input type="text" id="svDur" value="30"></div></div>' +
      '<div class="c"><div class="f-row"><label>价格（元）</label><input type="text" id="svPrice" placeholder="88"></div></div></div>' +
      '<div id="svMsg" class="msg"></div>';
    openModal('新增服务项目', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
      '<button type="button" class="btn btn-primary" onclick="saveService()">保存</button>');
  });
}

function saveService() {
  var name = trim(byId('svName').value);
  var cents = parseCents(byId('svPrice').value);
  var dur = Number(trim(byId('svDur').value)) || 30;
  if (!name) { byId('svMsg').innerHTML = '<span class="bad">项目名称不能为空</span>'; return; }
  if (!cents || cents <= 0) { byId('svMsg').innerHTML = '<span class="bad">价格必须大于 0，例如 88 或 88.50</span>'; return; }
  api('/api/services', 'POST', {
    name: name, category_id: Number(byId('svCat').value) || 0,
    duration_min: dur, price_cents: cents
  }, function () {
    dropRef('services');
    closeModal();
    toast('项目已添加');
    renderServices();
  }, function (msg) { byId('svMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function deactivateService(id) {
  if (!confirm('确认停用该项目？停用后开单时不再显示。')) { return; }
  api('/api/services/' + id, 'DELETE', null, function () {
    dropRef('services');
    toast('已停用');
    renderServices();
  }, function (msg) { toast(msg, true); });
}

/* ==================== 服务单 ==================== */

function renderServiceOrders() {
  var html = '<div class="page-head"><span class="page-title">服务单</span>' +
    '<span class="page-desc">开始服务时自动生成，也可从今日预约手工补录</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="openFromAppt()">从预约生成</button></div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="soList">加载中…</div></div>';
  byId('content').innerHTML = html;
  loadServiceOrders();
}

function loadServiceOrders() {
  api('/api/service-orders', 'GET', null, function (res) {
    var box = byId('soList');
    if (!box) { return; }
    box.innerHTML = tableHtml(res.items || [], [
      ['id', '服务单号', 'num'],
      ['appointment_id', '预约号', 'num'],
      ['staff_name', '技师', null, function (v) { return esc(v || '-'); }],
      ['status', '状态', null, function (v) { return statusTag(v); }],
      ['started_at', '开始', null, function (v) { return esc(v ? hhmm(v) : '-'); }],
      ['completed_at', '完成', null, function (v) { return esc(v ? hhmm(v) : '-'); }]
    ], function (row) {
      var s = '';
      if (row.status === 'pending') { s += '<a class="link-op" onclick="soAction(' + row.id + ',\'start\')">开始</a>'; }
      if (row.status === 'in_service') { s += '<a class="link-op" onclick="soAction(' + row.id + ',\'complete\')">完成</a>'; }
      return s || '<span class="small" style="color:#9ca3af">—</span>';
    });
  }, function (msg) {
    byId('soList').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function soAction(id, action) {
  api('/api/service-orders/' + id, 'POST', { action: action }, function () {
    toast(action === 'start' ? '已开始服务' : '服务已完成');
    loadServiceOrders();
  }, function (msg) { toast(msg, true); });
}

function openFromAppt() {
  api('/api/appointments?date=' + todayStr(), 'GET', null, function (res) {
    var items = res.items || [];
    var body = '<p style="font-size:12px;color:#6b7280;margin-bottom:10px">只列出今天还没开始服务、也还没有服务单的预约。正常流程下开始服务时会自动生成，这里用于补录。</p>';
    var any = false;
    for (var i = 0; i < items.length; i++) {
      var a = items[i];
      if (Number(a.service_order_id) > 0 || a.status === 'cancelled' || a.status === 'paid') { continue; }
      any = true;
      body += '<div class="kv" style="border-bottom:1px solid #f4f5f7;padding:8px 0"><span>' + esc(hhmm(a.start_at) + ' · ' + (a.member_name || '散客') + ' · ' + (a.service_name || '')) +
        '</span><b><button type="button" class="btn btn-sm" onclick="createSO(' + a.id + ')">生成服务单</button></b></div>';
    }
    if (!any) { body += '<div class="empty">今天没有可生成服务单的预约</div>'; }
    openModal('从预约生成服务单', body);
  }, function (msg) { toast(msg, true); });
}

function createSO(apptId) {
  api('/api/service-orders', 'POST', { appointment_id: apptId }, function (res) {
    closeModal();
    toast(res.already_exists ? '该预约已有服务单' : '服务单已生成');
    loadServiceOrders();
  }, function (msg) { toast(msg, true); });
}

/* ==================== 订单 ==================== */

function renderOrders() {
  var html = '<div class="page-head"><span class="page-title">订单记录</span>' +
    '<span class="page-desc">开单在「开单收银」完成，这里查询与核对</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="go(\'cashier\')">去开单</button></div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="orderList">加载中…</div></div>';
  byId('content').innerHTML = html;
  api('/api/orders', 'GET', null, function (res) {
    var box = byId('orderList');
    if (!box) { return; }
    box.innerHTML = tableHtml(res.items || [], [
      ['order_no', '单号'],
      ['member_name', '会员', null, function (v) { return esc(v || '散客'); }],
      ['subtotal_cents', '原价', 'money'],
      ['discount_cents', '优惠', 'money'],
      ['total_cents', '应收', 'money'],
      ['paid_cents', '已收', 'money'],
      ['status', '状态', null, function (v) { return statusTag(v); }],
      ['created_at', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
    ], function (row) { return '<a class="link-op" onclick="orderDetail(' + row.id + ')">详情</a>'; });
  }, function (msg) {
    byId('orderList').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function orderDetail(id) {
  api('/api/orders/' + id, 'GET', null, function (res) {
    var o = res.order;
    var body = '<div class="kv"><span>单号</span><b>' + esc(o.order_no) + '</b></div>' +
      '<div class="kv"><span>会员</span><b>' + esc(o.member_name || '散客') + '</b></div>' +
      '<div class="kv"><span>状态</span><b>' + statusTag(o.status) + '</b></div>' +
      '<div class="kv"><span>应收 / 已收</span><b>' + fmtMoney(o.total_cents) + ' / ' + fmtMoney(o.paid_cents) + '</b></div>' +
      '<div class="kv"><span>时间</span><b>' + esc(fmtDateTime(o.created_at)) + '</b></div>' +
      '<h3 style="font-size:13px;margin:14px 0 6px">项目明细</h3>' +
      tableHtml(res.items || [], [
        ['name_snapshot', '项目'], ['unit_price_cents', '单价', 'money'],
        ['qty', '数量', 'num'], ['amount_cents', '小计', 'money']
      ]) +
      '<h3 style="font-size:13px;margin:14px 0 6px">收款记录</h3>' +
      tableHtml(res.payments || [], [
        ['id', 'ID', 'num'], ['amount_cents', '金额', 'money'],
        ['method', '方式', null, function (v) { return esc(methodName(v)); }],
        ['created_at', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
      ]) +
      '<h3 style="font-size:13px;margin:14px 0 6px">退款记录</h3>' +
      tableHtml(res.refunds || [], [
        ['amount_cents', '金额', 'money'], ['reason', '原因'], ['created_at', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
      ]);
    openModal('订单详情', body);
  }, function (msg) { toast(msg, true); });
}

function methodName(m) {
  var map = { cash: '现金', card: '刷卡', other: '其他线下', wechat: '微信', alipay: '支付宝' };
  return map[m] || (m || '-');
}

/* ==================== 收款 / 退款 ==================== */

function renderPayments() {
  var html = '<div class="page-head"><span class="page-title">收款记录</span>' +
    '<span class="page-desc">开单时已自动收款，这里用于补登记</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="openPaymentModal()">补登记收款</button></div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="payList">加载中…</div></div>';
  byId('content').innerHTML = html;
  api('/api/payments', 'GET', null, function (res) {
    var box = byId('payList');
    if (!box) { return; }
    box.innerHTML = tableHtml(res.items || [], [
      ['id', 'ID', 'num'], ['order_no', '订单号'],
      ['amount_cents', '金额', 'money'],
      ['method', '方式', null, function (v) { return esc(methodName(v)); }],
      ['reference', '凭据', null, function (v) { return esc(v || '-'); }],
      ['created_at', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
    ]);
  }, function (msg) {
    byId('payList').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function openPaymentModal() {
  var body = '<div class="f-row"><label>订单 ID</label><input type="text" id="pmOrder" placeholder="在「订单记录」中查看"></div>' +
    '<div class="f-2"><div class="c l"><div class="f-row"><label>金额（元）</label><input type="text" id="pmAmount" placeholder="88"></div></div>' +
    '<div class="c"><div class="f-row"><label>方式</label><select id="pmMethod">' +
    '<option value="cash">现金</option><option value="card">刷卡</option><option value="other">其他线下</option></select></div></div></div>' +
    '<div class="f-row"><label>凭据号（可选）</label><input type="text" id="pmRef"></div>' +
    '<div id="pmMsg" class="msg"></div>';
  openModal('补登记收款', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="savePayment()">登记</button>');
}

function savePayment() {
  var orderId = Number(trim(byId('pmOrder').value));
  var cents = parseCents(byId('pmAmount').value);
  if (!orderId) { byId('pmMsg').innerHTML = '<span class="bad">请填写订单 ID</span>'; return; }
  if (!cents || cents <= 0) { byId('pmMsg').innerHTML = '<span class="bad">金额必须大于 0</span>'; return; }
  api('/api/payments', 'POST', {
    order_id: orderId, amount_cents: cents, method: byId('pmMethod').value,
    reference: trim(byId('pmRef').value),
    idempotency_key: 'pay-web-' + new Date().getTime()
  }, function () {
    closeModal();
    toast('收款已登记');
    refreshChip();
    renderPayments();
  }, function (msg) { byId('pmMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function renderRefunds() {
  var html = '<div class="page-head"><span class="page-title">退款记录</span>' +
    '<span class="page-desc">退款不删除原始收款，只追加记录</span>' +
    '<div class="actions"><button type="button" class="btn btn-primary" onclick="openRefundModal()">登记退款</button></div></div>';
  html += '<div class="panel"><div class="panel-body tight" id="refundList">加载中…</div></div>';
  byId('content').innerHTML = html;
  api('/api/refunds', 'GET', null, function (res) {
    var box = byId('refundList');
    if (!box) { return; }
    box.innerHTML = tableHtml(res.items || [], [
      ['id', 'ID', 'num'], ['order_no', '订单号'],
      ['amount_cents', '金额', 'money'], ['reason', '原因'],
      ['status', '状态', null, function (v) { return statusTag(v === 'completed' ? 'done' : v); }],
      ['created_at', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
    ]);
  }, function (msg) {
    byId('refundList').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function openRefundModal() {
  var body = '<div class="f-2"><div class="c l"><div class="f-row"><label>订单 ID</label><input type="text" id="rfOrder"></div></div>' +
    '<div class="c"><div class="f-row"><label>原收款 ID（可选）</label><input type="text" id="rfPayment"></div></div></div>' +
    '<div class="f-row"><label>退款金额（元）</label><input type="text" id="rfAmount"></div>' +
    '<div class="f-row"><label>退款原因</label><input type="text" id="rfReason" placeholder="例如：顾客取消钟点"></div>' +
    '<div class="tip" style="font-size:11px;color:#9ca3af">退款总额不能超过该订单已收金额。</div>' +
    '<div id="rfMsg" class="msg"></div>';
  openModal('登记退款', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="saveRefund()">确认退款</button>');
}

function saveRefund() {
  var orderId = Number(trim(byId('rfOrder').value));
  var cents = parseCents(byId('rfAmount').value);
  if (!orderId) { byId('rfMsg').innerHTML = '<span class="bad">请填写订单 ID</span>'; return; }
  if (!cents || cents <= 0) { byId('rfMsg').innerHTML = '<span class="bad">退款金额必须大于 0</span>'; return; }
  api('/api/refunds', 'POST', {
    order_id: orderId, payment_id: Number(trim(byId('rfPayment').value)) || 0,
    amount_cents: cents, reason: trim(byId('rfReason').value)
  }, function () {
    closeModal();
    toast('退款已登记');
    refreshChip();
    renderRefunds();
  }, function (msg) { byId('rfMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

/* ==================== 经营报表 ==================== */

function renderReports() {
  var end = todayStr(), start = addDays(end, -6);
  var inputStyle = 'height:34px;line-height:32px;padding:0 10px;border:1px solid #d1d5db;border-radius:6px;width:118px;font-size:13px';
  var html = '<div class="page-head"><span class="page-title">经营报表</span>' +
    '<span class="page-desc">按营业日查询历史收益，营业日切换点见「设置」</span>' +
    '<div class="actions">' +
    '<input type="text" id="reportStart" placeholder="开始 2026-12-01" value="' + esc(start) + '" style="' + inputStyle + '">' +
    '<span style="color:#9ca3af;font-size:12px;margin:0 6px">至</span>' +
    '<input type="text" id="reportEnd" placeholder="结束 2026-12-08" value="' + esc(end) + '" style="' + inputStyle + '">' +
    '<button type="button" class="btn btn-primary" onclick="loadReport()">查询</button>' +
    '<button type="button" class="btn" onclick="reportQuick(7)">近 7 天</button>' +
    '<button type="button" class="btn" onclick="reportQuick(30)">近 30 天</button>' +
    '<button type="button" class="btn" onclick="reportQuick(0)">本月</button>' +
    '</div></div>';
  html += '<div class="cards" id="reportKpi"></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">每日收益</span>' +
    '<span class="hint">按营业日汇总，点击行可查看当日明细</span></div>' +
    '<div class="panel-body tight" id="reportDaily">加载中…</div></div>' +
    '<div class="grid2"><div class="col wide"><div class="panel"><div class="panel-head"><span class="panel-title">项目销量</span></div>' +
    '<div class="panel-body tight" id="itemStats">加载中…</div></div></div>' +
    '<div class="col narrow"><div class="panel"><div class="panel-head"><span class="panel-title">员工业绩</span></div>' +
    '<div class="panel-body tight" id="staffStats">加载中…</div></div></div></div>';
  byId('content').innerHTML = html;
  loadReport();
}

/* days=0 表示本月 1 号至今 */
function reportQuick(days) {
  var end = todayStr();
  var start = days === 0 ? end.substring(0, 8) + '01' : addDays(end, -(days - 1));
  byId('reportStart').value = start;
  byId('reportEnd').value = end;
  loadReport();
}

function loadReport() {
  var s = trim(byId('reportStart') ? byId('reportStart').value : '');
  var e = trim(byId('reportEnd') ? byId('reportEnd').value : '');
  var re = /^\d{4}-\d{1,2}-\d{1,2}$/;
  if (!re.test(s) || !re.test(e)) {
    byId('reportDaily').innerHTML = '<div class="empty">日期格式应为 2026-12-08</div>';
    return;
  }
  byId('reportDaily').innerHTML = '加载中…';
  api('/api/reports/range?start=' + encodeURIComponent(s) + '&end=' + encodeURIComponent(e), 'GET', null, function (res) {
    var avg = res.order_count > 0 ? Math.round(res.paid_cents / res.order_count) : 0;
    byId('reportKpi').innerHTML = kpiCard('营业额', fmtMoney(res.paid_cents), '含卡内余额消费 ' + fmtMoney(res.balance_paid_cents || 0)) +
      kpiCard('实收现金', fmtMoney(res.cash_in_cents || 0), '现金 / 刷卡 / 微信') +
      kpiCard('充值（预收）', fmtMoney(res.recharge_cents || 0), '不算营业额') +
      kpiCard('退款', fmtMoney(res.refund_cents), '') +
      kpiCard('净收入', fmtMoney(res.net_cents), '') +
      kpiCard('订单数', esc(fmtNumber(res.order_count)), '客单价 ' + fmtMoney(avg));
    byId('reportDaily').innerHTML = tableHtml(res.daily || [], [
      ['date', '营业日', null, function (v) { return esc(prettyDate(v)); }],
      ['order_count', '单数', 'num'],
      ['paid_cents', '营业额', 'money'],
      ['cash_in_cents', '其中现金', 'money', function (v) { return esc(fmtMoney(v || 0)); }],
      ['recharge_cents', '充值', 'money', function (v) { return esc(fmtMoney(v || 0)); }],
      ['refund_cents', '退款', 'money'],
      ['net_cents', '净收入', 'money', function (v) { return '<b>' + fmtMoney(v) + '</b>'; }]
    ], null, '区间内没有记录');
    byId('itemStats').innerHTML = tableHtml(res.item_stats || [], [
      ['name', '项目'], ['qty', '数量', 'num'], ['amount_cents', '金额', 'money']
    ], null, '区间内没有销量');
    byId('staffStats').innerHTML = tableHtml(res.staff_stats || [], [
      ['staff_name', '员工', null, function (v) { return esc(v || '未关联'); }],
      ['order_count', '单数', 'num'], ['amount_cents', '金额', 'money']
    ], null, '区间内没有业绩');
  }, function (msg) {
    byId('reportDaily').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
    byId('itemStats').innerHTML = '';
    byId('staffStats').innerHTML = '';
    byId('reportKpi').innerHTML = '';
  });
}

/* ==================== 备份 ==================== */

function renderBackup() {
  var html = '<div class="page-head"><span class="page-title">数据备份</span>' +
    '<span class="page-desc">备份使用 SQLite 一致性快照，完成后自动做完整性校验</span>' +
    '<div class="actions"><button type="button" class="btn" onclick="closeDay()">结束营业检查</button>' +
    '<button type="button" class="btn btn-primary" onclick="doBackup()">立即备份</button></div></div>';
  html += '<div class="panel"><div class="panel-head"><span class="panel-title">备份文件</span>' +
    '<span class="hint" id="backupMsg"></span></div><div class="panel-body tight" id="backupList">加载中…</div></div>';
  byId('content').innerHTML = html;
  loadBackups();
}

function loadBackups() {
  api('/api/status', 'GET', null, function (res) {
    var box = byId('backupList');
    if (!box) { return; }
    box.innerHTML = tableHtml(res.backups || [], [
      ['name', '文件'],
      ['size', '大小', 'num', function (v) { return esc((Number(v || 0) / 1024).toFixed(0)) + ' KB'; }],
      ['verified', '完整性', null, function (v) { return Number(v) ? '<span class="tag tag-green">已校验</span>' : '<span class="tag tag-orange">未校验</span>'; }],
      ['mod_time', '时间', null, function (v) { return esc(fmtDateTime(v)); }]
    ], null, '还没有备份文件');
  }, function (msg) {
    byId('backupList').innerHTML = '<div class="empty">' + esc(msg) + '</div>';
  });
}

function doBackup() {
  byId('backupMsg').innerHTML = '正在备份…';
  api('/api/backup', 'POST', {}, function (res) {
    byId('backupMsg').innerHTML = '<span class="ok">已备份：' + esc(res.backup) + '</span>';
    toast('备份完成');
    loadBackups();
  }, function (msg) {
    byId('backupMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

function closeDay() {
  byId('backupMsg').innerHTML = '正在检查…';
  api('/api/close-day', 'POST', {}, function (res) {
    var text = '已备份：' + res.backup + '；' + (res.message || '');
    if (res.pending_orders && res.pending_orders.length > 0) {
      text += ' 还有 ' + res.pending_orders.length + ' 笔未结订单，请处理后再关机。';
    }
    byId('backupMsg').innerHTML = '<span class="' + (res.shutdown_ready ? 'ok' : 'bad') + '">' + esc(text) + '</span>';
    loadBackups();
  }, function (msg) {
    byId('backupMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

/* ==================== 设置 ==================== */

function renderSettings() {
  var html = '<div class="page-head"><span class="page-title">设置</span>' +
    '<span class="page-desc">账号、版本与系统信息</span></div>';
  html += '<div class="grid2"><div class="col wide">' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">门店信息</span>' +
    '<span class="hint">显示在顶部信息栏，可随时修改</span></div>' +
    '<div class="panel-body">' +
    '<div class="f-row"><label>门店名称</label><input type="text" id="shopNameInput" placeholder="例如：楚能美发 建设路店"></div>' +
    '<div class="f-row"><label>门店标识</label><input type="text" id="shopIdInput" placeholder="例如：SHOP-A"></div>' +
    '<div class="f-row"><label>门店地址</label><input type="text" id="shopAddrInput" placeholder="选填"></div>' +
    '<div class="f-row"><label>联系电话</label><input type="text" id="shopPhoneInput" placeholder="选填"></div>' +
    '<button type="button" class="btn btn-primary" onclick="saveShop()">保存门店信息</button>' +
    '<div id="shopMsg" class="msg"></div></div></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">员工账号</span>' +
    '<span class="more" onclick="openUserModal()">+ 新增账号</span></div>' +
    '<div class="panel-body tight" id="userList">加载中…</div></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">充值档位</span>' +
    '<span class="more" onclick="openPlanModal(0)">+ 新增档位</span></div>' +
    '<div class="panel-body tight" id="planList">加载中…</div></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">修改密码</span></div>' +
    '<div class="panel-body"><div class="f-row"><label>原密码</label><input type="password" id="pwdOld"></div>' +
    '<div class="f-row"><label>新密码</label><input type="password" id="pwdNew"></div>' +
    '<button type="button" class="btn btn-primary" onclick="changePwd()">保存新密码</button>' +
    '<div id="pwdMsg" class="msg"></div></div></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">版本更新</span></div>' +
    '<div class="panel-body"><div id="updateInfo" style="font-size:12px;line-height:1.9;color:#374151">尚未检查</div>' +
    '<div style="margin-top:12px"><button type="button" class="btn" onclick="checkUpdate()">检查更新</button>' +
    '<button type="button" class="btn btn-primary" onclick="applyUpdate()" style="margin-left:8px">立即更新</button></div>' +
    '<div id="updateStatus" class="msg"></div></div></div>' +
    '</div><div class="col narrow">' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">系统信息</span></div>' +
    '<div class="panel-body" id="sysInfo" style="font-size:12px;line-height:1.9;color:#374151">加载中…</div></div>' +
    '<div class="panel"><div class="panel-head"><span class="panel-title">数据维护</span>' +
    '<span class="hint">清空前自动备份</span></div>' +
    '<div class="panel-body"><div class="tip" style="margin-top:0">试运行结束、换季重来、或者测试数据太乱时用。' +
    '两种清空都会保留登录账号和门店设置，清空前会自动做一次备份。</div>' +
    '<div style="margin-top:10px"><button type="button" class="btn btn-sm" onclick="resetData(\'business\')">清空业务单据</button>' +
    '<button type="button" class="btn btn-sm btn-danger" onclick="resetData(\'factory\')" style="margin-left:8px">恢复出厂数据</button></div>' +
    '<div id="resetMsg" class="msg"></div></div></div>' +
    '</div></div>';
  byId('content').innerHTML = html;

  loadUsers();
  loadPlans();

  api('/api/shop', 'GET', null, function (res) {
    if (!byId('shopNameInput')) { return; }
    byId('shopNameInput').value = res.shop_name || '';
    byId('shopIdInput').value = res.shop_id || '';
    byId('shopAddrInput').value = res.address || '';
    byId('shopPhoneInput').value = res.phone || '';
  }, function () {});

  api('/api/status', 'GET', null, function (res) {
    var info = '<div class="kv"><span>版本</span><b>' + esc(res.version) + '</b></div>' +
      '<div class="kv"><span>门店</span><b>' + esc((res.shop_name || '未命名') + (res.shop_id ? '（' + res.shop_id + '）' : '')) + '</b></div>' +
      '<div class="kv"><span>监听地址</span><b>' + esc(res.address) + '</b></div>' +
      '<div class="kv"><span>营业日切换</span><b>' + esc(res.business_day_cutoff) + ' 点</b></div>' +
      '<div class="kv"><span>数据库完整性</span><b>' + esc(res.integrity) + '</b></div>' +
      '<div class="kv" style="word-break:break-all"><span>数据库路径</span><b>' + esc(res.database) + '</b></div>';
    byId('sysInfo').innerHTML = info;
  }, function (msg) {
    byId('sysInfo').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });

  api('/api/update/status', 'GET', null, function (res) {
    var box = byId('updateStatus');
    if (box) {
      box.innerHTML = res.state ? esc('当前升级状态：' + res.state + (res.version ? '（目标 ' + res.version + '）' : '')) : '';
    }
  }, function () {});
}

function changePwd() {
  var oldPwd = byId('pwdOld').value, newPwd = byId('pwdNew').value;
  if (!oldPwd || !newPwd) { byId('pwdMsg').innerHTML = '<span class="bad">请填写原密码和新密码</span>'; return; }
  api('/api/change-password', 'POST', { old_password: oldPwd, new_password: newPwd }, function () {
    byId('pwdMsg').innerHTML = '<span class="ok">密码已修改</span>';
    byId('pwdOld').value = '';
    byId('pwdNew').value = '';
  }, function (msg) { byId('pwdMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function saveShop() {
  var name = trim(byId('shopNameInput').value);
  if (name === '') {
    byId('shopMsg').innerHTML = '<span class="bad">门店名称不能为空</span>';
    return;
  }
  api('/api/shop', 'POST', {
    shop_name: name,
    shop_id: trim(byId('shopIdInput').value),
    address: trim(byId('shopAddrInput').value),
    phone: trim(byId('shopPhoneInput').value)
  }, function () {
    byId('shopMsg').innerHTML = '<span class="ok">已保存</span>';
    toast('门店信息已更新');
    loadStatus();
  }, function (msg) {
    byId('shopMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

var ROLE_NAMES = { admin: '店长（全部权限）', front_desk: '前台', stylist: '技师', cashier: '收银', maintainer: '维护' };

/* 清空数据：先在弹窗里说清楚删什么、留什么，再要求原样输入「清空数据」四个字，
   最后服务端还会自己再核一遍口令、并且先备份再删。 */
function resetData(scope, ackBalance) {
  var txt = scope === 'factory'
    ? '恢复出厂会清空：预约、服务单、订单、收款、退款、会员、员工、服务项目，并补回系统自带的会员等级和示例项目。'
    : '清空业务单据会清空：预约、服务单、订单、收款、退款、充值记录、余额流水、操作日志、营业日记录；会员、员工、服务项目保留。';
  if (!ackBalance) {
    var input = window.prompt(txt + '\n\n注意：会员卡里的余额也会一并清零（那是预收款，清空等于抹掉欠顾客的钱）。\n两种方式都保留登录账号和门店设置，清空前会自动备份。\n确认请原样输入：清空数据', '');
    if (input === null) { return; }
    if (trim(input) !== '清空数据') { toast('确认口令不对，已取消', true); return; }
  }
  var payload = { scope: scope, confirm: '清空数据' };
  if (ackBalance) { payload.balance_ack = true; }
  api('/api/admin/reset', 'POST', payload, function (res) {
    byId('resetMsg').innerHTML = '<span class="ok">已清空，备份文件：' + esc(res.backup) + '</span>';
    toast('数据已清空，可以重新开始测试');
    refs = { members: null, services: null, tiers: null, staff: null, categories: null };
    cart = [];
    chosenMember = null;
    go('dashboard');
  }, function (msg) {
    // 服务端发现有会员余额没消费完时会拒绝，这里再确认一次并带上知会标记。
    if (!ackBalance && msg.indexOf('储值余额') >= 0) {
      if (window.confirm(msg + '\n\n确实要连同余额一起清空吗？（清空前的备份文件可以找回）')) {
        resetData(scope, true);
        return;
      }
      toast('已取消清空', true);
    }
    byId('resetMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

function loadUsers() {
  var box = byId('userList');
  if (!box) { return; }
  api('/api/users', 'GET', null, function (res) {
    var list = res.items || [];
    var html = tableHtml(list, [
      ['username', '用户名'], ['display_name', '姓名'],
      ['role', '角色', null, function (v) { return esc(ROLE_NAMES[v] || v); }],
      ['active', '状态', null, function (v) { return Number(v) ? '<span class="tag tag-green">启用</span>' : '<span class="tag tag-gray">已停用</span>'; }],
      ['created_at', '创建时间', null, function (v) { return esc(fmtDateTime(v)); }]
    ], function (row) {
      var btn = '<button type="button" class="btn btn-sm" onclick="resetUserPwd(' + row.id + ')">改密码</button> ';
      if (Number(row.id) === Number(currentUser.id)) { return btn; }
      btn += Number(row.active) ?
        '<button type="button" class="btn btn-sm btn-danger" onclick="toggleUser(' + row.id + ',0)">停用</button>' :
        '<button type="button" class="btn btn-sm" onclick="toggleUser(' + row.id + ',1)">启用</button>';
      return btn;
    });
    box.innerHTML = html || '<div class="empty">还没有账号</div>';
  }, function (msg) { box.innerHTML = '<div class="empty">' + esc(msg) + '</div>'; });
}

function openUserModal() {
  var sel = '';
  for (var k in ROLE_NAMES) { if (ROLE_NAMES.hasOwnProperty(k)) { sel += '<option value="' + k + '">' + ROLE_NAMES[k] + '</option>'; } }
  var body = '<div class="f-row"><label>用户名（登录用，3-20 位字母数字下划线）</label><input type="text" id="nuName" autocomplete="off"></div>' +
    '<div class="f-row"><label>姓名（显示在右上角）</label><input type="text" id="nuDisplay" autocomplete="off"></div>' +
    '<div class="f-row"><label>初始密码（至少 6 位）</label><input type="password" id="nuPwd" autocomplete="off"></div>' +
    '<div class="f-row"><label>角色</label><select id="nuRole">' + sel + '</select></div>' +
    '<div class="tip">角色决定能做什么：前台可开单收款、技师只能做单和签到、收银只能收钱、维护只看报表和备份。建好后把用户名和密码当面交给员工。</div>';
  openModal('新增账号', body, '<button type="button" class="btn" onclick="closeModal()">取消</button>' +
    '<button type="button" class="btn btn-primary" onclick="submitUser()">创建账号</button>');
}

function submitUser() {
  var body = {
    username: (byId('nuName').value || '').replace(/^\s+|\s+$/g, ''),
    display_name: (byId('nuDisplay').value || '').replace(/^\s+|\s+$/g, ''),
    password: byId('nuPwd').value || '',
    role: byId('nuRole').value
  };
  if (!body.username) { toast('请填用户名', true); return; }
  if (body.password.length < 6) { toast('密码至少 6 位', true); return; }
  api('/api/users', 'POST', body, function () {
    closeModal();
    toast('账号已创建，可以登录了');
    loadUsers();
  }, function (msg) { toast(msg, true); });
}

function resetUserPwd(id) {
  var pwd = window.prompt('输入新密码（至少 6 位）。保存后该账号的登录状态会立即失效。', '');
  if (!pwd) { return; }
  api('/api/users/' + id, 'POST', { action: 'reset_password', password: pwd }, function () {
    toast('密码已重置');
  }, function (msg) { toast(msg, true); });
}

function toggleUser(id, active) {
  api('/api/users/' + id, 'POST', { action: 'toggle', active: active }, function () {
    toast(active ? '账号已启用' : '账号已停用');
    loadUsers();
  }, function (msg) { toast(msg, true); });
}

function checkUpdate() {
  byId('updateInfo').innerHTML = '正在检查…';
  api('/api/update/check', 'GET', null, function (res) {
    state.updateInfo = res;
    var text = '当前版本：' + esc(res.current_version) + '<br>最新版本：' + esc(res.latest_version);
    if (res.has_update) {
      text += '<br>更新时间：' + esc(fmtISO(res.published_at)) + '<br>更新说明：' + esc(res.notes || '无');
    } else {
      text += '<br>已是最新版本。';
    }
    byId('updateInfo').innerHTML = text;
  }, function (msg) {
    state.updateInfo = null;
    byId('updateInfo').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

function applyUpdate() {
  if (!state.updateInfo || !state.updateInfo.has_update) {
    byId('updateInfo').innerHTML = '<span class="bad">请先「检查更新」，确认有新版本后再更新</span>';
    return;
  }
  api('/api/update/apply', 'POST', {}, function (res) {
    byId('updateInfo').innerHTML = '更新已开始（目标版本 ' + esc(res.version) + '），正在等待服务重启…';
    var count = 0;
    var timer = setInterval(function () {
      api('/api/update/status', 'GET', null, function (st) {
        if (st.state === 'done') {
          clearInterval(timer);
          byId('updateInfo').innerHTML = '<span class="ok">更新完成，请刷新页面后继续使用</span>';
        } else if (st.state && st.state.indexOf('failed') === 0) {
          clearInterval(timer);
          byId('updateInfo').innerHTML = '<span class="bad">更新失败：' + esc(st.state.substring(7)) + '</span>';
        } else {
          count++;
          if (count > 90) { clearInterval(timer); byId('updateInfo').innerHTML = '<span class="bad">更新超时，请查看 saas.log</span>'; }
        }
      }, function () {
        count++;
        if (count > 90) { clearInterval(timer); byId('updateInfo').innerHTML = '<span class="bad">更新超时，请查看 saas.log</span>'; }
      });
    }, 2000);
  }, function (msg) {
    byId('updateInfo').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

/* ==================== 初始化 ==================== */

function init() {
  byId('loginForm').onsubmit = function () {
    var data = { username: byId('username').value, password: byId('password').value };
    byId('loginMsg').innerHTML = '正在登录…';
    api('/api/login', 'POST', data, function (res) {
      token = res.token;
      currentUser = res.user;
      try { localStorage.setItem('w7_token', token); } catch (e) {}
      showApp();
    }, function (msg) { byId('loginMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
    return false;
  };

  byId('btnLogout').onclick = function () {
    api('/api/logout', 'POST', {}, function () {}, function () {});
    token = '';
    currentUser = null;
    try { localStorage.removeItem('w7_token'); } catch (e) {}
    showLogin('已退出');
  };

  byId('modalMask').onclick = function (e) {
    var e2 = e || window.event;
    if ((e2.target || e2.srcElement).id === 'modalMask') { closeModal(); }
  };

  document.onkeydown = function (e) {
    var e2 = e || window.event;
    if (e2.keyCode === 27) { closeModal(); }
  };

  var saved = '';
  try { saved = localStorage.getItem('w7_token') || ''; } catch (e) {}
  if (!saved) {
    // 本地没令牌，没什么可等的，直接亮登录页（此时遮罩还没渲染完，感知不到闪）。
    showLogin('');
    return;
  }
  token = saved;
  // 一次往返就够：/api/me 通得过说明令牌有效，顺带拿到服务端认的身份（账号页要用 currentUser.id 判断「不能停用自己」）。
  // 401 时 api() 内部已经调 showLogin('登录已过期…')，这里不要再用空消息覆盖掉。
  api('/api/me', 'GET', null, function (me) {
    currentUser = me;
    showApp();
  }, function () {
    if (byId('login').style.display === 'block') { hideBoot(); } else { showLogin(''); }
  });
}

// DOM 一就绪就跑，不等图片/图标全部加载完（IE11 的 complete 会多等几百毫秒，遮罩会显得久）。
if (document.readyState === 'loading') {
  document.onreadystatechange = function () {
    if (document.readyState !== 'loading') { document.onreadystatechange = null; init(); }
  };
} else {
  init();
}
