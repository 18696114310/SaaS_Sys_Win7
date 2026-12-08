/* SaaS_Sys_Win7 静态前端：纯 ES5 + XMLHttpRequest，兼容 Windows 7 上的 IE11 / 旧版 Chrome。 */
var token = '';
var currentUser = null;
var currentTab = 'dashboard';

function byId(id) { return document.getElementById(id); }
function esc(v) {
  if (v === null || typeof v === 'undefined') { return ''; }
  return String(v).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}
function fmtMoney(cents) {
  var n = Number(cents || 0);
  return '¥' + (n / 100).toFixed(2);
}
function todayStr() {
  var d = new Date();
  var m = d.getMonth() + 1;
  var day = d.getDate();
  return d.getFullYear() + '-' + (m < 10 ? '0' : '') + m + '-' + (day < 10 ? '0' : '') + day;
}
function nowLocal() {
  var d = new Date();
  var pad = function (n) { return n < 10 ? '0' + n : '' + n; };
  return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + 'T' + pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':00';
}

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
    } else {
      if (fail) { fail((res && res.error) ? res.error : ('HTTP ' + xhr.status)); }
    }
  };
  try { xhr.send(data ? JSON.stringify(data) : null); } catch (e3) { if (fail) { fail('请求发送失败: ' + e3.message); } }
}

function showLogin(msg) {
  byId('app').style.display = 'none';
  byId('login').style.display = 'block';
  byId('loginMsg').innerHTML = esc(msg || '');
}
function showApp() {
  byId('login').style.display = 'none';
  byId('app').style.display = 'block';
  byId('who').innerHTML = esc(currentUser.display_name || currentUser.username) + '（' + esc(currentUser.role) + '）';
  buildNav();
  loadStatus();
  go('dashboard');
}

var tabs = [
  ['dashboard', '工作台'], ['members', '会员'], ['tiers', '会员等级'], ['staff', '员工'],
  ['services', '服务项目'], ['appointments', '预约'], ['serviceOrders', '服务单'],
  ['orders', '订单'], ['payments', '收款'], ['refunds', '退款'],
  ['reports', '经营报表'], ['backup', '备份'], ['settings', '设置']
];

function buildNav() {
  var html = '';
  for (var i = 0; i < tabs.length; i++) {
    html += '<a id="nav-' + tabs[i][0] + '" onclick="go(\'' + tabs[i][0] + '\')">' + tabs[i][1] + '</a>';
  }
  byId('nav').innerHTML = html;
}

function go(tab) {
  currentTab = tab;
  for (var i = 0; i < tabs.length; i++) {
    var el = byId('nav-' + tabs[i][0]);
    if (el) { el.className = (tabs[i][0] === tab) ? 'active' : ''; }
  }
  var renderers = {
    dashboard: renderDashboard, members: renderMembers, tiers: renderTiers, staff: renderStaff,
    services: renderServices, appointments: renderAppointments, serviceOrders: renderServiceOrders,
    orders: renderOrders, payments: renderPayments, refs: renderRefunds, refunds: renderRefunds,
    reports: renderReports, backup: renderBackup, settings: renderSettings
  };
  (renderers[tab] || renderDashboard)();
}

function loadStatus() {
  api('/api/status', 'GET', null, function (res) {
    byId('version').innerHTML = 'v' + esc(res.version || '');
    var banner = byId('banner');
    if (res.degraded) {
      banner.style.display = 'block';
      banner.innerHTML = '数据库处于只读保护状态：完整性检查未通过。请勿继续营业，联系维护人员从备份恢复。';
    } else {
      banner.style.display = 'none';
    }
  }, function (msg) {
    byId('banner').style.display = 'block';
    byId('banner').innerHTML = esc(msg);
  });
}

function tableFrom(items, columns, actionsFn) {
  if (!items || items.length === 0) { return '<div class="empty">暂无数据</div>'; }
  var html = '<div class="card-row"><table><thead><tr>';
  for (var c = 0; c < columns.length; c++) { html += '<th>' + esc(columns[c][1]) + '</th>'; }
  if (actionsFn) { html += '<th>操作</th>'; }
  html += '</tr></thead><tbody>';
  for (var i = 0; i < items.length; i++) {
    html += '<tr>';
    for (var j = 0; j < columns.length; j++) {
      var col = columns[j];
      var v = items[i][col[0]];
      if (col[2] === 'money') { v = fmtMoney(v); }
      html += '<td>' + esc(v) + '</td>';
    }
    if (actionsFn) { html += '<td class="actions">' + actionsFn(items[i]) + '</td>'; }
    html += '</tr>';
  }
  html += '</tbody></table></div>';
  return html;
}

function inputField(f, value) {
  var v = (typeof value === 'undefined' || value === null) ? '' : value;
  var html = '<div class="form-row"><label>' + esc(f.label) + '</label>';
  if (f.type === 'select') {
    html += '<select name="' + f.name + '">';
    for (var i = 0; i < f.options.length; i++) {
      var selected = (String(f.options[i][0]) === String(v)) ? ' selected' : '';
      html += '<option value="' + esc(f.options[i][0]) + '"' + selected + '>' + esc(f.options[i][1]) + '</option>';
    }
    html += '</select>';
  } else if (f.type === 'textarea') {
    html += '<textarea name="' + f.name + '" rows="3" style="width:320px" placeholder="' + esc(f.placeholder || '') + '">' + esc(v) + '</textarea>';
  } else {
    var type = (f.type === 'datetime-local') ? 'datetime-local' : 'text';
    var def = (f.name === 'start_at' && !v) ? nowLocal() : v;
    html += '<input type="' + type + '" name="' + f.name + '" value="' + esc(def) + '" placeholder="' + esc(f.placeholder || '') + '">';
  }
  html += '</div>';
  return html;
}

function formFor(fields, submitLabel, onSubmit) {
  var html = '<div class="panel"><h2>新增/登记</h2><form id="theForm">';
  for (var i = 0; i < fields.length; i++) { html += inputField(fields[i]); }
  html += '<div class="form-actions"><button type="submit">' + esc(submitLabel) + '</button></div></form><div id="formMsg" class="msg"></div></div>';
  setTimeout(function () {
    var form = byId('theForm');
    if (form) {
      form.onsubmit = function () {
        var data = {};
        for (var i = 0; i < fields.length; i++) {
          var el = form.elements[fields[i].name];
          var val = el ? el.value : '';
          if (fields[i].name !== 'items') {
            if (fields[i].numeric && val !== '') { val = Number(val); }
          }
          data[fields[i].name] = val;
        }
        onSubmit(data);
        return false;
      };
    }
  }, 0);
  return html;
}

function reloadCurrent() { go(currentTab); }

function renderDashboard() {
  byId('content').innerHTML = '<div class="panel"><h2>营业概览</h2><div id="kpi">加载中…</div></div>' +
    '<div class="panel"><h2>快捷操作</h2><p><a href="javascript:go(\'appointments\')">创建预约</a> ｜ ' +
    '<a href="javascript:go(\'orders\')">开单结账</a> ｜ <a href="javascript:go(\'backup\')">立即备份</a></p></div>';
  api('/api/reports/daily?date=' + todayStr(), 'GET', null, function (res) {
    var html = '<div class="kpi">今日收款<div class="num">' + fmtMoney(res.paid_cents) + '</div></div>' +
      '<div class="kpi">今日退款<div class="num">' + fmtMoney(res.refund_cents) + '</div></div>' +
      '<div class="kpi">订单数<div class="num">' + esc(res.order_count) + '</div></div>' +
      '<div class="kpi">净收入<div class="num">' + fmtMoney(res.net_cents) + '</div></div>';
    byId('kpi').innerHTML = html;
  }, function (msg) { byId('kpi').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

var genericSections = {
  members: {
    title: '会员管理', list: '/api/members', create: '/api/members',
    fields: [
      { name: 'name', label: '姓名', required: true },
      { name: 'phone', label: '手机号' },
      { name: 'tier_id', label: '等级ID(1普通)', numeric: true },
      { name: 'notes', label: '备注' }
    ],
    columns: [['id', 'ID'], ['name', '姓名'], ['phone', '手机号'], ['tier_name', '等级'], ['discount_bp', '折扣(万分比)'], ['created_at', '创建时间']]
  },
  tiers: {
    title: '会员等级', list: '/api/tiers', create: '/api/tiers',
    fields: [{ name: 'name', label: '等级名称' }, { name: 'discount_bp', label: '折扣(10000=不打折)', numeric: true }],
    columns: [['id', 'ID'], ['name', '名称'], ['discount_bp', '折扣(万分比)'], ['active', '启用']]
  },
  staff: {
    title: '员工管理', list: '/api/staff', create: '/api/staff', remove: '/api/staff',
    fields: [
      { name: 'name', label: '姓名' }, { name: 'phone', label: '手机号' },
      { name: 'role', label: '岗位', type: 'select', options: [['stylist', '发型师'], ['front_desk', '前台'], ['cashier', '收银员'], ['admin', '店长']] },
      { name: 'skills', label: '技能' }
    ],
    columns: [['id', 'ID'], ['name', '姓名'], ['phone', '手机号'], ['role', '岗位'], ['skills', '技能'], ['active', '在职']]
  },
  services: {
    title: '服务项目', list: '/api/services', create: '/api/services', remove: '/api/services',
    fields: [
      { name: 'name', label: '项目名称' }, { name: 'category_id', label: '分类ID', numeric: true },
      { name: 'duration_min', label: '时长(分钟)', numeric: true }, { name: 'price_cents', label: '价格(分)', numeric: true }
    ],
    columns: [['id', 'ID'], ['name', '名称'], ['category_name', '分类'], ['duration_min', '时长(分)'], ['price_cents', '价格', 'money']]
  }
};

function renderGeneric(key) {
  var cfg = genericSections[key];
  var html = '<div class="panel"><h2>' + esc(cfg.title) + '</h2><div id="list">加载中…</div></div>';
  html += formFor(cfg.fields, '保存', function (data) {
    api(cfg.create, 'POST', data, function () { byId('formMsg').innerHTML = '<span class="ok">保存成功</span>'; reloadCurrent(); },
      function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
  });
  byId('content').innerHTML = html;
  api(cfg.list, 'GET', null, function (res) {
    var actions = null;
    if (cfg.remove) {
      actions = function (row) { return '<a href="javascript:removeItem(\'' + key + '\',' + row.id + ')">停用</a>'; };
    }
    byId('list').innerHTML = tableFrom(res.items, cfg.columns, actions);
  }, function (msg) { byId('list').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function removeItem(key, id) {
  if (!confirm('确认停用这条记录？')) { return; }
  api(genericSections[key].remove + '/' + id, 'DELETE', null, function () { reloadCurrent(); }, function (msg) { alert(msg); });
}

function renderMembers() { renderGeneric('members'); }
function renderTiers() { renderGeneric('tiers'); }
function renderStaff() { renderGeneric('staff'); }
function renderServices() { renderGeneric('services'); }

function renderAppointments() {
  var fields = [
    { name: 'member_id', label: '会员ID(散客填0)', numeric: true },
    { name: 'staff_id', label: '员工ID', numeric: true },
    { name: 'service_item_id', label: '项目ID', numeric: true },
    { name: 'start_at', label: '开始时间', type: 'datetime-local' },
    { name: 'notes', label: '备注' }
  ];
  var html = '<div class="panel"><h2>预约列表</h2><div class="form-row"><label>日期</label><input type="text" id="filterDate" value="' + todayStr() + '">' +
    '<button type="button" class="btn" onclick="loadAppointments()">查询</button></div><div id="list">加载中…</div></div>';
  html += formFor(fields, '创建预约', function (data) {
    if (data.start_at && data.start_at.indexOf('T') > 0 && data.start_at.length === 16) { data.start_at = data.start_at + ':00+08:00'; }
    api('/api/appointments', 'POST', data, function () { byId('formMsg').innerHTML = '<span class="ok">预约成功</span>'; loadAppointments(); },
      function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
  });
  byId('content').innerHTML = html;
  loadAppointments();
}

function loadAppointments() {
  var d = byId('filterDate') ? byId('filterDate').value : '';
  api('/api/appointments?date=' + encodeURIComponent(d), 'GET', null, function (res) {
    var columns = [['id', 'ID'], ['member_name', '会员'], ['staff_name', '员工'], ['service_name', '项目'], ['start_at', '开始'], ['end_at', '结束'], ['status', '状态']];
    byId('list').innerHTML = tableFrom(res.items, columns, function (row) {
      var s = '';
      if (row.status === 'booked') { s += '<a href="javascript:apptAction(' + row.id + ',\'checkin\')">签到</a>'; }
      if (row.status === 'checked_in') { s += '<a href="javascript:apptAction(' + row.id + ',\'complete\')">完成</a>'; }
      if (row.status !== 'cancelled' && row.status !== 'completed') { s += '<a href="javascript:apptAction(' + row.id + ',\'cancel\')">取消</a>'; }
      return s;
    });
  }, function (msg) { byId('list').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function apptAction(id, action) {
  api('/api/appointments/' + id, 'POST', { action: action }, function () { loadAppointments(); }, function (msg) { alert(msg); });
}

function renderServiceOrders() {
  byId('content').innerHTML = '<div class="panel"><h2>服务单</h2><div id="list">加载中…</div></div>' +
    '<div class="panel"><h2>手工创建服务单</h2><form id="soForm">' +
    '<div class="form-row"><label>预约ID</label><input type="text" name="appointment_id"></div>' +
    '<div class="form-actions"><button type="submit">创建</button></div></form><div id="formMsg" class="msg"></div></div>';
  byId('soForm').onsubmit = function () {
    var v = this.elements.appointment_id.value;
    api('/api/service-orders', 'POST', { appointment_id: Number(v) }, function () { reloadCurrent(); }, function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
    return false;
  };
  loadServiceOrders();
}

function loadServiceOrders() {
  api('/api/service-orders', 'GET', null, function (res) {
    var columns = [['id', 'ID'], ['appointment_id', '预约ID'], ['staff_name', '员工'], ['status', '状态'], ['started_at', '开始'], ['completed_at', '完成']];
    byId('list').innerHTML = tableFrom(res.items, columns, function (row) {
      var s = '';
      if (row.status === 'pending') { s += '<a href="javascript:soAction(' + row.id + ',\'start\')">开始</a>'; }
      if (row.status === 'in_service') { s += '<a href="javascript:soAction(' + row.id + ',\'complete\')">完成</a>'; }
      return s;
    });
  }, function (msg) { byId('list').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function soAction(id, action) {
  api('/api/service-orders/' + id, 'POST', { action: action }, function () { loadServiceOrders(); }, function (msg) { alert(msg); });
}

function renderOrders() {
  var fields = [
    { name: 'member_id', label: '会员ID(散客0)', numeric: true },
    { name: 'service_order_id', label: '服务单ID(可0)', numeric: true },
    { name: 'items', label: '项目JSON', type: 'textarea', placeholder: '[{"service_item_id":1,"qty":1}]' },
    { name: 'idempotency_key', label: '幂等键(可空)' }
  ];
  var html = '<div class="panel"><h2>订单列表</h2><div id="list">加载中…</div></div>';
  html += formFor(fields, '开单', function (data) {
    try { data.items = JSON.parse(data.items); } catch (e) { byId('formMsg').innerHTML = '<span class="bad">项目JSON格式错误</span>'; return; }
    api('/api/orders', 'POST', data, function () { byId('formMsg').innerHTML = '<span class="ok">开单成功</span>'; reloadCurrent(); },
      function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
  });
  html += '<div class="panel" id="detail" style="display:none"></div>';
  byId('content').innerHTML = html;
  api('/api/orders', 'GET', null, function (res) {
    var columns = [['id', 'ID'], ['order_no', '单号'], ['member_name', '会员'], ['status', '状态'], ['subtotal_cents', '原价', 'money'], ['discount_cents', '优惠', 'money'], ['total_cents', '应收', 'money'], ['paid_cents', '已收', 'money'], ['created_at', '时间']];
    byId('list').innerHTML = tableFrom(res.items, columns, function (row) {
      return '<a href="javascript:orderDetail(' + row.id + ')">详情</a>';
    });
  }, function (msg) { byId('list').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function orderDetail(id) {
  var box = byId('detail');
  box.style.display = 'block';
  box.innerHTML = '加载中…';
  api('/api/orders/' + id, 'GET', null, function (res) {
    var o = res.order;
    var html = '<h2>订单 ' + esc(o.order_no) + '（' + esc(o.status) + '）</h2>' +
      '<p>应收 ' + fmtMoney(o.total_cents) + '，已收 ' + fmtMoney(o.paid_cents) + '</p>' +
      '<h3>项目明细</h3>' + tableFrom(res.items, [['name_snapshot', '项目'], ['unit_price_cents', '单价', 'money'], ['qty', '数量'], ['amount_cents', '小计', 'money']]) +
      '<h3>收款记录</h3>' + tableFrom(res.payments, [['id', 'ID'], ['amount_cents', '金额', 'money'], ['method', '方式'], ['created_at', '时间']]) +
      '<h3>退款记录</h3>' + tableFrom(res.refunds, [['id', 'ID'], ['amount_cents', '金额', 'money'], ['reason', '原因'], ['created_at', '时间']]);
    box.innerHTML = html;
  }, function (msg) { box.innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function renderPayments() {
  var fields = [
    { name: 'order_id', label: '订单ID', numeric: true },
    { name: 'amount_cents', label: '金额(分)', numeric: true },
    { name: 'method', label: '方式', type: 'select', options: [['cash', '现金'], ['card', '刷卡'], ['other', '其他线下']] },
    { name: 'reference', label: '凭据号' },
    { name: 'idempotency_key', label: '幂等键(可空)' }
  ];
  var html = '<div class="panel"><h2>收款记录</h2><div id="list">加载中…</div></div>';
  html += formFor(fields, '登记收款', function (data) {
    if (!data.idempotency_key) { data.idempotency_key = 'pay-web-' + new Date().getTime(); }
    api('/api/payments', 'POST', data, function () { byId('formMsg').innerHTML = '<span class="ok">收款成功</span>'; reloadCurrent(); },
      function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
  });
  byId('content').innerHTML = html;
  api('/api/payments', 'GET', null, function (res) {
    byId('list').innerHTML = tableFrom(res.items, [['id', 'ID'], ['order_no', '单号'], ['amount_cents', '金额', 'money'], ['method', '方式'], ['reference', '凭据'], ['created_at', '时间']]);
  }, function (msg) { byId('list').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function renderRefunds() {
  var fields = [
    { name: 'order_id', label: '订单ID', numeric: true },
    { name: 'payment_id', label: '原收款ID', numeric: true },
    { name: 'amount_cents', label: '退款金额(分)', numeric: true },
    { name: 'reason', label: '原因' }
  ];
  var html = '<div class="panel"><h2>退款记录</h2><div id="list">加载中…</div></div>';
  html += formFor(fields, '登记退款', function (data) {
    api('/api/refunds', 'POST', data, function () { byId('formMsg').innerHTML = '<span class="ok">退款登记成功</span>'; reloadCurrent(); },
      function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
  });
  byId('content').innerHTML = html;
  api('/api/refunds', 'GET', null, function (res) {
    byId('list').innerHTML = tableFrom(res.items, [['id', 'ID'], ['order_no', '单号'], ['amount_cents', '金额', 'money'], ['reason', '原因'], ['status', '状态'], ['created_at', '时间']]);
  }, function (msg) { byId('list').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function renderReports() {
  byId('content').innerHTML = '<div class="panel"><h2>经营报表</h2>' +
    '<div class="form-row"><label>营业日</label><input type="text" id="reportDate" value="' + todayStr() + '">' +
    '<button type="button" class="btn" onclick="loadReport()">查询</button></div><div id="report">加载中…</div></div>';
  loadReport();
}

function loadReport() {
  var d = byId('reportDate') ? byId('reportDate').value : '';
  api('/api/reports/daily?date=' + encodeURIComponent(d), 'GET', null, function (res) {
    var html = '<div class="kpi">收款<div class="num">' + fmtMoney(res.paid_cents) + '</div></div>' +
      '<div class="kpi">退款<div class="num">' + fmtMoney(res.refund_cents) + '</div></div>' +
      '<div class="kpi">净收入<div class="num">' + fmtMoney(res.net_cents) + '</div></div>' +
      '<div class="kpi">订单数<div class="num">' + esc(res.order_count) + '</div></div>' +
      '<h3>项目销量</h3>' + tableFrom(res.item_stats, [['name', '项目'], ['qty', '数量'], ['amount_cents', '金额', 'money']]) +
      '<h3>员工业绩</h3>' + tableFrom(res.staff_stats, [['staff_name', '员工'], ['order_count', '订单数'], ['amount_cents', '金额', 'money']]);
    byId('report').innerHTML = html;
  }, function (msg) { byId('report').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function renderBackup() {
  byId('content').innerHTML = '<div class="panel"><h2>数据备份</h2>' +
    '<p>备份使用 SQLite 一致性快照，完成后自动做完整性校验。结束营业前请执行一次备份。</p>' +
    '<button type="button" class="btn" onclick="doBackup()">立即备份</button><div id="backupMsg" class="msg"></div>' +
    '<div id="backupList" style="margin-top:12px">加载中…</div></div>' +
    '<div class="panel"><h2>结束营业</h2><button type="button" class="btn" onclick="closeDay()">检查并备份</button><div id="closeMsg" class="msg"></div></div>';
  loadBackups();
}

function loadBackups() {
  api('/api/status', 'GET', null, function (res) {
    byId('backupList').innerHTML = tableFrom(res.backups, [['name', '文件'], ['size', '字节'], ['verified', '已校验'], ['mod_time', '时间']]);
  }, function (msg) { byId('backupList').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function doBackup() {
  byId('backupMsg').innerHTML = '正在备份…';
  api('/api/backup', 'POST', {}, function (res) {
    byId('backupMsg').innerHTML = '<span class="ok">备份成功：' + esc(res.backup) + '</span>';
    loadBackups();
  }, function (msg) { byId('backupMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function closeDay() {
  byId('closeMsg').innerHTML = '正在检查…';
  api('/api/close-day', 'POST', {}, function (res) {
    var text = '备份成功：' + esc(res.backup) + '；' + esc(res.message);
    if (res.pending_orders && res.pending_orders.length > 0) {
      text += ' 还有 ' + res.pending_orders.length + ' 笔未结订单，请处理后再关机。';
    }
    byId('closeMsg').innerHTML = '<span class="' + (res.shutdown_ready ? 'ok' : 'bad') + '">' + text + '</span>';
  }, function (msg) { byId('closeMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
}

function renderSettings() {
  byId('content').innerHTML = '<div class="panel"><h2>修改密码</h2><form id="pwdForm">' +
    '<div class="form-row"><label>原密码</label><input type="password" name="old_password"></div>' +
    '<div class="form-row"><label>新密码</label><input type="password" name="new_password"></div>' +
    '<div class="form-actions"><button type="submit">修改</button></div></form><div id="formMsg" class="msg"></div></div>' +
    '<div class="panel"><h2>版本更新</h2><div id="updateInfo">加载中…</div>' +
    '<div id="updateStatus" class="msg"></div>' +
    '<div class="form-actions"><button type="button" onclick="checkUpdate()">检查更新</button>' +
    '<button type="button" onclick="applyUpdate()">立即更新</button></div></div>' +
    '<div class="panel"><h2>系统信息</h2><div id="sysInfo">加载中…</div></div>';
  byId('pwdForm').onsubmit = function () {
    var data = { old_password: this.elements.old_password.value, new_password: this.elements.new_password.value };
    api('/api/change-password', 'POST', data, function () { byId('formMsg').innerHTML = '<span class="ok">密码已修改</span>'; },
      function (msg) { byId('formMsg').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
    return false;
  };
  api('/api/status', 'GET', null, function (res) {
    byId('sysInfo').innerHTML = '<p>版本：' + esc(res.version) + '</p><p>监听：' + esc(res.address) + '</p>' +
      '<p>数据库：' + esc(res.database) + '</p><p>完整性：' + esc(res.integrity) + '</p>' +
      '<p>营业日切换：' + esc(res.business_day_cutoff) + ' 点</p>';
  }, function (msg) { byId('sysInfo').innerHTML = '<span class="bad">' + esc(msg) + '</span>'; });
  api('/api/update/status', 'GET', null, function (res) {
    var box = byId('updateStatus');
    if (box) { box.innerHTML = '当前升级状态：' + esc(res.state || '无') + (res.version ? '（目标 ' + esc(res.version) + '）' : ''); }
  }, function () {});
}

var latestInfo = null;

function checkUpdate() {
  byId('updateInfo').innerHTML = '正在检查…';
  api('/api/update/check', 'GET', null, function (res) {
    latestInfo = res;
    var text = '当前版本：' + esc(res.current_version) + '<br>最新版本：' + esc(res.latest_version);
    if (res.has_update) {
      text += '<br>更新说明：' + esc(res.notes || '无') + '<br>发布时间：' + esc(res.published_at || '');
    } else {
      text += '<br>已是最新版本。';
    }
    byId('updateInfo').innerHTML = text;
  }, function (msg) {
    byId('updateInfo').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

function applyUpdate() {
  if (!latestInfo || !latestInfo.has_update) {
    byId('updateInfo').innerHTML = '<span class="bad">请先检查更新，确认有新版本后再更新</span>';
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
          if (count > 90) {
            clearInterval(timer);
            byId('updateInfo').innerHTML = '<span class="bad">更新超时，请查看 saas.log</span>';
          }
        }
      }, function () {
        count++;
        if (count > 90) {
          clearInterval(timer);
          byId('updateInfo').innerHTML = '<span class="bad">更新超时，请查看 saas.log</span>';
        }
      });
    }, 2000);
  }, function (msg) {
    byId('updateInfo').innerHTML = '<span class="bad">' + esc(msg) + '</span>';
  });
}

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
  var saved = '';
  try { saved = localStorage.getItem('w7_token') || ''; } catch (e) {}
  if (saved) {
    token = saved;
    api('/api/status', 'GET', null, function (res) {
      currentUser = { username: 'admin', display_name: '管理员', role: 'admin' };
      showApp();
    }, function () { showLogin(''); });
  } else {
    showLogin('');
  }
}

if (document.readyState === 'loading') {
  document.onreadystatechange = function () { if (document.readyState === 'complete') { init(); } };
} else {
  init();
}
