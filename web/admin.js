'use strict';

const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));

const protocolMeta = {
  http: {
    icon: 'i-external',
    name: 'HTTP',
    sub: 'FILE PORTAL',
    desc: '浏览器直连的文件门户，内置拖拽上传、在线预览与目录管理。',
  },
  webdav: {
    icon: 'i-folder',
    name: 'WebDAV',
    sub: 'MOUNTABLE DRIVE',
    desc: '把共享目录挂载成网络磁盘，适合 RaiDrive、WinSCP 与自动化脚本。',
  },
  ftp: {
    icon: 'i-terminal',
    sub: 'LEGACY TRANSFER',
    name: 'FTP',
    desc: '面向传统客户端的文件传输入口，兼容 FileZilla、WinSCP 与各类设备。',
  },
  smb: {
    icon: 'i-server',
    name: 'SMB',
    sub: 'WINDOWS SHARE',
    desc: '为 Windows 与 NAS 客户端提供原生共享体验，支持浏览、写入与重命名。',
  },
};

const viewMeta = {
  overview: { title: '总览', kicker: 'CONTROL CENTER' },
  protocols: { title: '协议', kicker: 'PROTOCOL MATRIX' },
  settings: { title: '偏好设置', kicker: 'PREFERENCES' },
  logs: { title: '运行日志', kicker: 'LIVE TELEMETRY' },
};

let state = null;
let draft = null;
let draftDirty = false;
let activeView = 'overview';
let currentLog = 'app';
let logAutoScroll = true;
let pollTimer = null;
let confirmResolver = null;

document.addEventListener('DOMContentLoaded', init);

async function init() {
  bindEvents();
  $('#passwordInput').type = 'password';
  await refresh(false);
  setView('overview');
  pollTimer = window.setInterval(() => {
    if (document.visibilityState === 'visible') refresh(true);
  }, 4500);
  window.setInterval(() => {
    if (document.visibilityState === 'visible' && activeView === 'logs') loadLogs(true);
  }, 5000);
}

function bindEvents() {
  document.addEventListener('click', handleClick);
  document.addEventListener('change', handleChange);
  document.addEventListener('input', handleInput);
  $('#refreshBtn').addEventListener('click', async () => {
    $('#refreshBtn').classList.add('is-busy');
    await refresh(false);
    $('#refreshBtn').classList.remove('is-busy');
    toast('状态已刷新', 'success');
  });
  $('#quitBtn').addEventListener('click', askQuit);
  $('#saveSettingsBtn').addEventListener('click', saveSettings);
  $('#heroFolderBtn').addEventListener('click', openFolder);
  $('#openFolderBtn').addEventListener('click', openFolder);
  $('#openPortalBtn').addEventListener('click', openPortal);
  $('#heroPortalBtn').addEventListener('click', openPortal);
  $('#rebootBtn')?.addEventListener('click', () => location.reload());
  $('#togglePassword').addEventListener('click', () => {
    const input = $('#passwordInput');
    input.type = input.type === 'password' ? 'text' : 'password';
  });
  $('#copyCredentialsBtn').addEventListener('click', () => {
    if (!draft) return;
    copyText(`用户名：${draft.username}\n密码：${draft.password}`).then(() => toast('登录凭据已复制', 'success'));
  });
  $('#resetPasswordBtn').addEventListener('click', resetPassword);
  $('#refreshLogsBtn').addEventListener('click', () => loadLogs(false));
  $('#modalCancel').addEventListener('click', () => closeConfirm(false));
  $('#modalConfirm').addEventListener('click', () => closeConfirm(true));
  $('#confirmModal').addEventListener('click', (event) => {
    if (event.target === $('#confirmModal')) closeConfirm(false);
  });
  $('#settingsForm').addEventListener('submit', (event) => {
    event.preventDefault();
    saveSettings();
  });
  $('#logOutput').addEventListener('scroll', (event) => {
    const el = event.target;
    logAutoScroll = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
  });
}

function handleClick(event) {
  const navTarget = event.target.closest('[data-nav]');
  if (navTarget) {
    event.preventDefault();
    setView(navTarget.dataset.nav);
    return;
  }

  const copyTarget = event.target.closest('[data-copy]');
  if (copyTarget) {
    event.preventDefault();
    copyText(copyTarget.dataset.copy).then(() => toast('已复制到剪贴板', 'success'));
    return;
  }

  const restartTarget = event.target.closest('[data-restart-protocol]');
  if (restartTarget) {
    event.preventDefault();
    restartProtocol(restartTarget.dataset.restartProtocol);
    return;
  }

  const applyPortTarget = event.target.closest('[data-apply-port]');
  if (applyPortTarget) {
    event.preventDefault();
    applyProtocolPort(applyPortTarget.dataset.applyPort);
    return;
  }

  const openTarget = event.target.closest('[data-open-endpoint]');
  if (openTarget) {
    event.preventDefault();
    const url = openTarget.dataset.openEndpoint;
    if (url) window.open(url, '_blank', 'noopener');
    return;
  }

  const logTarget = event.target.closest('[data-log]');
  if (logTarget) {
    event.preventDefault();
    currentLog = logTarget.dataset.log;
    $$('#logTabs button').forEach((btn) => btn.classList.toggle('is-active', btn === logTarget));
    loadLogs(false);
    return;
  }

  const viewTarget = event.target.closest('[data-goto-logs]');
  if (viewTarget) {
    currentLog = viewTarget.dataset.gotoLogs || 'app';
    setView('logs');
  }
}

function handleChange(event) {
  const toggle = event.target.closest('input[data-toggle-protocol]');
  if (toggle) {
    setProtocol(toggle.dataset.toggleProtocol, toggle.checked);
    return;
  }

  if (!draft || !state) return;
  if (event.target.id === 'authEnabled') {
    draft.authEnabled = event.target.checked;
    draftDirty = true;
    updateAuthDisabled();
    return;
  }
  if (event.target.id === 'readOnlyInput') {
    draft.readOnly = event.target.checked;
    if (draft.readOnly) draft.uploadOnly = false;
    draftDirty = true;
    syncPolicyChecks();
    return;
  }
  if (event.target.id === 'uploadOnlyInput') {
    draft.uploadOnly = event.target.checked;
    if (draft.uploadOnly) draft.readOnly = false;
    draftDirty = true;
    syncPolicyChecks();
    return;
  }
  if (event.target.id === 'noDeleteInput') {
    draft.noDelete = event.target.checked;
    draftDirty = true;
    return;
  }
  if (event.target.id === 'autoStartInput') {
    draft.autoStart = event.target.checked;
    draftDirty = true;
    return;
  }

  const autoPort = event.target.closest('input[data-auto-port]');
  if (autoPort) {
    const name = autoPort.dataset.autoPort;
    if (!draft.protocols[name]) return;
    draft.protocols[name].autoPort = autoPort.checked;
    draftDirty = true;
    markDirty();
    toast(`${protocolMeta[name].name} 端口自动避让已${autoPort.checked ? '开启' : '关闭'}，保存后生效`, 'success');
  }
}

function handleInput(event) {
  if (!draft || !state) return;
  const id = event.target.id;
  if (id === 'rootInput') {
    draft.root = event.target.value;
    draftDirty = true;
  } else if (id === 'usernameInput') {
    draft.username = event.target.value;
    draftDirty = true;
  } else if (id === 'passwordInput') {
    draft.password = event.target.value;
    draftDirty = true;
  } else if (id === 'smbShareInput') {
    draft.smbShare = event.target.value;
    draftDirty = true;
  } else if (id === 'smbWorkgroupInput') {
    draft.smbWorkgroup = event.target.value;
    draftDirty = true;
  }

  const portInput = event.target.closest('input[data-port-input]');
  if (portInput) {
    const name = portInput.dataset.portInput;
    const value = Number(portInput.value);
    if (draft.protocols[name]) {
      draft.protocols[name].port = Number.isFinite(value) ? value : 0;
      draftDirty = true;
      markDirty();
    }
  }
}

async function refresh(silent) {
  try {
    const next = await api('/api/state');
    state = next;
    if (!draft || !draftDirty) {
      draft = deepClone(state.settings);
    }
    renderChrome();
    if (activeView === 'overview') renderOverview();
    if (activeView === 'protocols' && !draftDirty) renderProtocolStack();
    if (activeView === 'settings' && !draftDirty) syncSettingsForm();
    if (!silent) renderAll();
  } catch (error) {
    const pill = $('#livePill');
    pill.className = 'live-pill is-error';
    pill.innerHTML = '<span></span><b>连接中断</b>';
    if (!silent) toast(error.message, 'error');
  }
}

function renderAll() {
  if (!state) return;
  renderChrome();
  renderOverview();
  renderProtocolStack();
  if (!draftDirty) syncSettingsForm();
}

function renderChrome() {
  if (!state) return;
  const running = state.protocols.filter((p) => p.running).length;
  const errors = state.protocols.filter((p) => p.error).length;
  const total = state.protocols.length;
  const pill = $('#livePill');
  if (errors > 0) {
    pill.className = 'live-pill is-error';
    pill.innerHTML = `<span></span><b>${errors} 项需要处理</b>`;
  } else if (running > 0) {
    pill.className = 'live-pill is-online';
    pill.innerHTML = `<span></span><b>${running} 个协议在线</b>`;
  } else {
    pill.className = 'live-pill';
    pill.innerHTML = '<span></span><b>全部暂停</b>';
  }

  setText('#appVersion', state.version || '1.0.0');
  setText('#footVersion', `v${state.version || '1.0.0'}`);
  setText('#navProtocolCount', String(running));
  setText('#protocolRunningStat', String(running));
  setText('#primaryIP', state.primaryIP || '未连接');
  setText('#hostnameLabel', state.hostname || '');
  setText('#heroOnlineCount', String(running));
  setText('#authBadge', state.settings.authEnabled ? '访问保护已开启' : '未启用密码');
  setText('#hostBadge', `${state.hostname || '本机'} · ${state.primaryIP || '无局域网地址'}`);
  const engine = (state.engineVersion || '').replace(/^goshs\s*/i, 'goshs ');
  setText('#engineShort', state.engineReady ? (engine || 'engine ready') : 'engine missing');

  const heroTitle = $('#heroTitle');
  const heroText = $('#heroText');
  if (running === 0) {
    heroTitle.textContent = '共享节点正在待机。';
    heroText.textContent = errors ? '部分协议启动失败，请打开协议页面检查端口或共享目录。' : '开启需要的协议，文件就会重新出现在局域网中。';
  } else if (errors > 0) {
    heroTitle.textContent = '文件已上线，细节还差一点。';
    heroText.textContent = `${running} 个协议正在提供服务，另有 ${errors} 项需要检查。当前共享目录：${state.settings.root}`;
  } else {
    heroTitle.textContent = '把文件，放在触手可及的地方。';
    heroText.textContent = `通过 ${running} 种协议向局域网提供 ${state.settings.root}，当前入口 ${state.primaryIP || '127.0.0.1'}。无需云端，也无需上传。`;
  }
  void total;
}

function renderOverview() {
  if (!state) return;
  const running = state.protocols.filter((p) => p.running).length;
  const total = state.protocols.length;
  const rootName = baseName(state.settings.root);
  const uptime = humanDuration(Date.now() - new Date(state.startedAt).getTime());
  const engineText = state.engineReady ? (state.engineVersion || 'goshs 已就绪') : '引擎缺失';

  $('#metricGrid').innerHTML = [
    metricCard('在线协议', `${running}<em> / ${total}</em>`, '独立启停，按需开放', 'i-plug'),
    metricCard('本机地址', state.primaryIP || '未发现', state.hostname || 'localhost', 'i-wifi'),
    metricCard('共享目录', escapeHtml(rootName), escapeHtml(state.settings.root), 'i-folder', true),
    metricCard('运行时长', uptime, escapeHtml(engineText), 'i-clock', true),
  ].join('');

  $('#overviewProtocols').innerHTML = state.protocols.map(overviewProtocolCard).join('');
  renderEndpoints();
}

function renderEndpoints() {
  if (!state) return;
  const rows = state.protocols.filter((p) => p.running && p.endpoints?.length).map((p) => {
    const endpoint = p.endpoints[0];
    return `
      <div class="endpoint-row" data-protocol="${p.name}">
        <span class="endpoint-tag">${escapeHtml(p.label)}</span>
        <span class="endpoint-value" title="${escapeAttr(endpoint)}">${escapeHtml(endpoint)}</span>
        <button class="icon-button" data-copy="${escapeAttr(endpoint)}" title="复制地址"><svg><use href="#i-copy"/></svg></button>
      </div>`;
  });
  $('#endpointList').innerHTML = rows.length ? rows.join('') : '<div class="empty-state">当前没有在线协议。打开协议页面启动一个入口。</div>';
}

function metricCard(label, value, sub, icon, small = false) {
  return `
    <article class="metric">
      <div class="metric-top"><span>${escapeHtml(label)}</span><svg><use href="#${icon}"/></svg></div>
      <strong class="${small ? 'small' : ''}">${value}</strong>
      <sub title="${escapeAttr(sub)}">${sub}</sub>
    </article>`;
}

function overviewProtocolCard(p) {
  const meta = protocolMeta[p.name];
  const endpoint = p.endpoints?.[0] || expectedEndpoint(p);
  const status = statusInfo(p);
  const port = p.running ? p.port : p.preferredPort;
  return `
    <article class="protocol-card" data-protocol="${p.name}">
      <div class="proto-head">
        <span class="proto-icon"><svg><use href="#${meta.icon}"/></svg></span>
        <span class="status-dot ${status.className}">${status.label}</span>
      </div>
      <div class="proto-name"><strong>${escapeHtml(p.label)}</strong><span>${escapeHtml(meta.sub)}</span></div>
      <div class="proto-endpoint" data-copy="${escapeAttr(endpoint)}" title="${escapeAttr(endpoint)}">${escapeHtml(endpoint)}</div>
      <div class="proto-foot">
        <span class="port-chip">PORT ${port}</span>
        <div class="proto-actions">
          <label class="switch" title="${p.running ? '停止' : '启动'} ${escapeAttr(p.label)}">
            <input type="checkbox" data-toggle-protocol="${p.name}" ${p.running ? 'checked' : ''}><span></span>
          </label>
          <button class="icon-button" data-copy="${escapeAttr(endpoint)}" title="复制地址"><svg><use href="#i-copy"/></svg></button>
        </div>
      </div>
    </article>`;
}

function renderProtocolStack() {
  if (!state) return;
  const cards = state.protocols.map(detailProtocolCard);
  $('#protocolStack').innerHTML = cards.join('');
}

function detailProtocolCard(p) {
  const meta = protocolMeta[p.name];
  const status = statusInfo(p);
  const endpoint = p.endpoints?.[0] || expectedEndpoint(p);
  const draftProto = draft?.protocols?.[p.name] || { port: p.preferredPort, autoPort: p.autoPort };
  return `
    <article class="protocol-detail" data-protocol="${p.name}">
      <div class="protocol-detail-left">
        <div class="protocol-title-row">
          <span class="proto-icon"><svg><use href="#${meta.icon}"/></svg></span>
          <div>
            <h3>${escapeHtml(p.label)}</h3>
            <p>${escapeHtml(meta.sub)} · <span class="status-dot ${status.className}">${status.label}</span></p>
          </div>
        </div>
        <p class="protocol-desc">${escapeHtml(meta.desc)}</p>
        <div class="proto-endpoint" data-copy="${escapeAttr(endpoint)}" title="${escapeAttr(endpoint)}">${escapeHtml(endpoint)}</div>
      </div>
      <div class="protocol-detail-right">
        <div class="detail-row">
          <span>监听端口</span>
          <div class="field-inline">
            <input class="port-input" type="number" min="1024" max="65535" value="${draftProto.port}" data-port-input="${p.name}" aria-label="${escapeAttr(p.label)} 端口">
            <label class="mini-label"><input type="checkbox" data-auto-port="${p.name}" ${draftProto.autoPort ? 'checked' : ''}>自动避让</label>
            <button class="text-button" data-apply-port="${p.name}">应用</button>
          </div>
        </div>
        <div class="detail-row">
          <span>当前状态</span>
          <div class="detail-actions">
            <button class="button button-ghost" data-restart-protocol="${p.name}"><svg><use href="#i-refresh"/></svg>重启</button>
            <label class="switch"><input type="checkbox" data-toggle-protocol="${p.name}" ${p.running ? 'checked' : ''}><span></span></label>
          </div>
        </div>
        <div class="detail-row">
          <span>快捷操作</span>
          <div class="detail-actions">
            <button class="text-button" data-copy="${escapeAttr(endpoint)}"><svg><use href="#i-copy"/></svg>复制地址</button>
            <button class="text-button" data-goto-logs="${p.name}"><svg><use href="#i-terminal"/></svg>日志</button>
          </div>
        </div>
        ${p.error ? `<div class="error-banner">${escapeHtml(p.error)}</div>` : ''}
        <p class="protocol-note">${escapeHtml(p.note || '')}${p.running && p.port !== draftProto.port ? ` 当前实际端口为 ${p.port}。` : ''}</p>
      </div>
    </article>`;
}

function syncSettingsForm() {
  if (!draft) return;
  $('#rootInput').value = draft.root || '';
  $('#authEnabled').checked = !!draft.authEnabled;
  $('#usernameInput').value = draft.username || '';
  $('#passwordInput').value = draft.password || '';
  $('#readOnlyInput').checked = !!draft.readOnly;
  $('#uploadOnlyInput').checked = !!draft.uploadOnly;
  $('#noDeleteInput').checked = !!draft.noDelete;
  $('#autoStartInput').checked = !!draft.autoStart;
  $('#smbShareInput').value = draft.smbShare || '';
  $('#smbWorkgroupInput').value = draft.smbWorkgroup || '';
  updateAuthDisabled();
}

function updateAuthDisabled() {
  const enabled = $('#authEnabled').checked;
  $('#usernameInput').disabled = !enabled;
  $('#passwordInput').disabled = !enabled;
  $('#togglePassword').disabled = !enabled;
  $('#resetPasswordBtn').disabled = !enabled;
}

function syncPolicyChecks() {
  $('#readOnlyInput').checked = !!draft.readOnly;
  $('#uploadOnlyInput').checked = !!draft.uploadOnly;
}

async function setProtocol(name, enabled) {
  try {
    await api('/api/protocol', {
      method: 'POST',
      body: JSON.stringify({ name, enabled }),
    });
    if (draft?.protocols?.[name]) draft.protocols[name].enabled = enabled;
    toast(`${protocolMeta[name].name} 已${enabled ? '启动' : '停止'}`, 'success');
  } catch (error) {
    toast(error.message, 'error');
  }
  await refresh(true);
}

async function restartProtocol(name) {
  try {
    await api('/api/restart', { method: 'POST', body: JSON.stringify({ name }) });
    toast(`${protocolMeta[name].name} 已重启`, 'success');
  } catch (error) {
    toast(error.message, 'error');
  }
  await refresh(true);
}

async function applyProtocolPort(name) {
  const proto = draft?.protocols?.[name];
  if (!proto) return;
  try {
    await api('/api/port', {
      method: 'POST',
      body: JSON.stringify({ name, port: proto.port, autoPort: proto.autoPort }),
    });
    toast(`${protocolMeta[name].name} 端口设置已应用`, 'success');
  } catch (error) {
    toast(error.message, 'error');
  }
  await refresh(false);
  if (draft && state) {
    draftDirty = JSON.stringify(draft) !== JSON.stringify(state.settings);
  }
}

async function saveSettings() {
  if (!draft) return;
  if (draft.readOnly && draft.uploadOnly) {
    toast('只读模式与仅上传模式不能同时启用', 'error');
    return;
  }
  const button = $('#saveSettingsBtn');
  button.classList.add('is-busy');
  button.disabled = true;
  try {
    const result = await api('/api/apply', {
      method: 'POST',
      body: JSON.stringify({ settings: draft, restart: true }),
    });
    draftDirty = false;
    if (result.warnings?.length) {
      result.warnings.forEach((message) => toast(message, 'error'));
    } else {
      toast('配置已保存，协议已按新设置重启', 'success');
    }
    await refresh(false);
  } catch (error) {
    toast(error.message, 'error');
  } finally {
    button.classList.remove('is-busy');
    button.disabled = false;
  }
}

async function resetPassword() {
  const ok = await confirmAction('重新生成密码？', '所有已连接的客户端需要重新登录。', '生成新密码');
  if (!ok) return;
  try {
    const result = await api('/api/reset-password', { method: 'POST', body: JSON.stringify({}) });
    if (draft) draft.password = result.password;
    draftDirty = false;
    await refresh(false);
    toast(`新密码：${result.password}`, 'success');
  } catch (error) {
    toast(error.message, 'error');
  }
}

async function openFolder() {
  try {
    await api('/api/open-folder', { method: 'POST', body: JSON.stringify({}) });
    toast('已在桌面打开共享目录', 'success');
  } catch (error) {
    toast(error.message, 'error');
  }
}

function openPortal() {
  if (!state) return;
  const http = state.protocols.find((p) => p.name === 'http' && p.running);
  if (!http || !http.endpoints?.length) {
    toast('HTTP 协议尚未启动，请先开启文件门户', 'error');
    return;
  }
  window.open(http.endpoints[0], '_blank', 'noopener');
}

async function askQuit() {
  const ok = await confirmAction('退出 LumaShare？', '所有协议会安全停止，正在传输的文件可能中断。', '退出应用');
  if (!ok) return;
  try {
    await api('/api/shutdown', { method: 'POST', body: JSON.stringify({}) });
    document.body.innerHTML = `
      <div style="min-height:100vh;display:grid;place-items:center;background:#070a0f;color:#f3f7fb;font-family:'Segoe UI','Microsoft YaHei UI',sans-serif;text-align:center;padding:24px">
        <div>
          <div style="width:58px;height:58px;border-radius:18px;margin:0 auto 18px;background:rgba(200,255,122,.08);border:1px solid rgba(200,255,122,.18);display:grid;place-items:center;color:#c8ff7a;font-size:24px">✓</div>
          <h1 style="margin:0 0 8px;font-size:28px;letter-spacing:-.04em">LumaShare 已退出</h1>
          <p style="color:#7f8b9d;font-size:12px">文件协议已全部停止，可以安全关闭此页面。</p>
        </div>
      </div>`;
  } catch (error) {
    toast(error.message, 'error');
  }
}

async function loadLogs(quiet) {
  const output = $('#logOutput');
  try {
    const result = await api(`/api/logs?name=${encodeURIComponent(currentLog)}`);
    $('#logPath').textContent = result.path || '';
    if (!result.content) {
      output.textContent = '暂无日志。协议启动后会在这里留下运行记录。';
    } else {
      output.textContent = result.content;
    }
    if (logAutoScroll) output.scrollTop = output.scrollHeight;
  } catch (error) {
    if (!quiet) toast(error.message, 'error');
  }
}

function setView(name) {
  if (!viewMeta[name]) return;
  activeView = name;
  $$('.nav-item').forEach((item) => item.classList.toggle('is-active', item.dataset.nav === name));
  $$('.view').forEach((view) => view.classList.toggle('is-active', view.dataset.view === name));
  $('#viewTitle').textContent = viewMeta[name].title;
  $('#viewKicker').textContent = viewMeta[name].kicker;
  if (name === 'overview') renderOverview();
  if (name === 'protocols') renderProtocolStack();
  if (name === 'settings' && !draftDirty) syncSettingsForm();
  if (name === 'logs') loadLogs(false);
  $('.main').scrollTo({ top: 0, behavior: 'smooth' });
}

function confirmAction(title, text, confirmLabel) {
  $('#modalTitle').textContent = title;
  $('#modalText').textContent = text;
  $('#modalConfirm').textContent = confirmLabel || '确认';
  $('#confirmModal').hidden = false;
  return new Promise((resolve) => {
    confirmResolver = resolve;
  });
}

function closeConfirm(value) {
  $('#confirmModal').hidden = true;
  if (confirmResolver) {
    const resolve = confirmResolver;
    confirmResolver = null;
    resolve(value);
  }
}

async function api(path, options = {}) {
  const headers = { 'Content-Type': 'application/json', ...(options.headers || {}) };
  if (state?.csrfToken) headers['X-Luma-Admin'] = state.csrfToken;
  const response = await fetch(path, { ...options, headers });
  const text = await response.text();
  let data = {};
  if (text) {
    try { data = JSON.parse(text); } catch { data = { error: text }; }
  }
  if (!response.ok) throw new Error(data.error || `请求失败（${response.status}）`);
  return data;
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    document.execCommand('copy');
    area.remove();
  }
}

function toast(message, type = '') {
  const el = document.createElement('div');
  el.className = `toast ${type ? `is-${type}` : ''}`;
  el.textContent = message;
  $('#toastStack').appendChild(el);
  window.setTimeout(() => {
    el.classList.add('is-out');
    window.setTimeout(() => el.remove(), 260);
  }, type === 'error' ? 6200 : 3600);
}

function statusInfo(p) {
  if (p.error) return { className: 'is-error', label: '需检查' };
  if (p.running) return { className: 'is-on', label: '运行中' };
  return { className: '', label: '已暂停' };
}

function expectedEndpoint(p) {
  const ip = state?.primaryIP || '127.0.0.1';
  if (p.name === 'smb') return `\\\\${ip}\\${state?.settings?.smbShare || 'LumaShare'}`;
  const scheme = p.name === 'ftp' ? 'ftp' : 'http';
  return `${scheme}://${ip}:${p.preferredPort}/`;
}

function markDirty() {
  const button = $('#saveSettingsBtn');
  if (button && !button.classList.contains('is-busy')) button.classList.add('is-dirty');
}

function baseName(path) {
  if (!path) return '';
  const clean = path.replace(/[\\/]+$/, '');
  return clean.split(/[\\/]/).pop() || clean;
}

function humanDuration(ms) {
  if (!Number.isFinite(ms) || ms < 0) return '刚刚开始';
  const minutes = Math.floor(ms / 60000);
  if (minutes < 1) return '不到 1 分钟';
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours < 24) return rest ? `${hours} 小时 ${rest} 分` : `${hours} 小时`;
  const days = Math.floor(hours / 24);
  return `${days} 天 ${hours % 24} 小时`;
}

function setText(selector, text) {
  const el = $(selector);
  if (el) el.textContent = text;
}

function deepClone(value) {
  return JSON.parse(JSON.stringify(value));
}

function escapeHtml(value) {
  return String(value ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

function escapeAttr(value) {
  return escapeHtml(value).replaceAll('`', '&#96;');
}

