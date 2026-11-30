'use strict';

const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));

let info = {};
let path = '';
let entries = [];
let listData = null;
let selected = new Set();
let viewMode = 'grid';
let searchTerm = '';
let promptResolver = null;
let confirmResolver = null;
let dragDepth = 0;
let activeUpload = null;
let uploadCancelled = false;

document.addEventListener('DOMContentLoaded', init);

async function init() {
  bindEvents();
  path = new URLSearchParams(location.search).get('path') || '';
  try {
    info = await api('/__api/info');
    hydrateInfo();
    await loadList(path, false);
  } catch (error) {
    toast(error.message, 'error');
  }
}

function bindEvents() {
  document.addEventListener('click', handleClick);
  document.addEventListener('change', handleChange);
  $('#searchInput').addEventListener('input', (event) => {
    searchTerm = event.target.value.trim().toLowerCase();
    renderFiles();
  });
  $('#newFolderBtn').addEventListener('click', newFolder);
  $('#uploadBtn').addEventListener('click', () => $('#fileInput').click());
  $('#fileInput').addEventListener('change', (event) => {
    uploadFiles(Array.from(event.target.files || []));
    event.target.value = '';
  });
  $('#bulkDeleteBtn').addEventListener('click', deleteSelected);
  $('#clearSelection').addEventListener('click', clearSelection);
  $('#cancelUploadBtn').addEventListener('click', cancelUpload);
  $('#promptCancel').addEventListener('click', () => closePrompt(null));
  $('#promptConfirm').addEventListener('click', () => closePrompt($('#promptInput').value));
  $('#promptInput').addEventListener('keydown', (event) => {
    if (event.key === 'Enter') {
      event.preventDefault();
      closePrompt($('#promptInput').value);
    }
  });
  $('#confirmCancel').addEventListener('click', () => closeConfirm(false));
  $('#confirmOk').addEventListener('click', () => closeConfirm(true));
  $('#promptModal').addEventListener('click', (event) => {
    if (event.target === $('#promptModal')) closePrompt(null);
  });
  $('#confirmModal').addEventListener('click', (event) => {
    if (event.target === $('#confirmModal')) closeConfirm(false);
  });
  document.addEventListener('keydown', handleKeydown);
  bindDragEvents();
}

function handleClick(event) {
  const viewButton = event.target.closest('[data-view-mode]');
  if (viewButton) {
    viewMode = viewButton.dataset.viewMode;
    $$('#fileToolbarViewToggle button, .view-toggle button').forEach((btn) => {
      btn.classList.toggle('is-active', btn.dataset.viewMode === viewMode);
    });
    $('#fileGrid').classList.toggle('is-list', viewMode === 'list');
    return;
  }

  const crumb = event.target.closest('[data-crumb]');
  if (crumb) {
    navigate(crumb.dataset.crumb);
    return;
  }

  const openButton = event.target.closest('[data-open]');
  if (openButton) {
    const name = openButton.dataset.open;
    const isDir = openButton.dataset.isDir === '1';
    if (isDir) navigate(joinPath(path, name));
    else openFile(name, openButton.dataset.kind || 'file');
    return;
  }

  const actionButton = event.target.closest('[data-action]');
  if (actionButton) {
    event.preventDefault();
    event.stopPropagation();
    const name = actionButton.dataset.name;
    const action = actionButton.dataset.action;
    if (action === 'download') downloadFile(name);
    if (action === 'copy') copyFileLink(name);
    if (action === 'rename') renameItem(name);
    if (action === 'delete') deleteItem(name);
  }
}

function handleChange(event) {
  const checkbox = event.target.closest('.file-check');
  if (!checkbox) return;
  const name = checkbox.dataset.name;
  if (checkbox.checked) selected.add(name);
  else selected.delete(name);
  const card = checkbox.closest('.file-card');
  if (card) card.classList.toggle('is-selected', checkbox.checked);
  updateSelectionUI();
}

function handleKeydown(event) {
  const tag = (event.target.tagName || '').toLowerCase();
  const isTyping = tag === 'input' || tag === 'textarea';
  if (event.key === '/' && !isTyping) {
    event.preventDefault();
    $('#searchInput').focus();
  }
  if (event.key === 'Escape') {
    if (!$('#promptModal').hidden) return closePrompt(null);
    if (!$('#confirmModal').hidden) return closeConfirm(false);
    if (selected.size) clearSelection();
  }
}

function hydrateInfo() {
  $('#rootTitle').textContent = info.rootName || '共享文件';
  $('#userName').textContent = info.username || '访客';
  $('#userInitial').textContent = (info.username || 'L').slice(0, 1).toUpperCase();
  $('#authLabel').textContent = info.authEnabled ? '访问保护' : '开放访问';
  $('#nodeAddress').textContent = location.host;
  $('#railHost').textContent = info.rootName || '本机节点';
  $('#railAddress').textContent = location.host;
  $('#railMode').textContent = info.readOnly ? '只读共享' : info.uploadOnly ? '仅上传共享' : '可写共享';
  $('#railModeDetail').textContent = info.authEnabled ? '登录凭据已验证' : '未启用访问密码';
  $('#uploadBtn').hidden = !!info.readOnly;
  $('#newFolderBtn').hidden = !!info.readOnly;
  document.title = `${info.rootName || '文件'} · LumaShare`;
  if (info.readOnly) toast('当前共享目录处于只读模式', '');
}

async function loadList(target, pushHistory = true) {
  const data = await api(`/__api/list?path=${encodeURIComponent(target || '')}`);
  path = data.path || '';
  entries = data.entries || [];
  listData = data;
  selected.clear();
  $('#searchInput').value = '';
  searchTerm = '';
  renderBreadcrumbs();
  renderFiles();
  updateSelectionUI();
  if (pushHistory) {
    const next = path ? `${location.pathname}?path=${encodeURIComponent(path)}` : location.pathname;
    history.replaceState(null, '', next);
  }
}

function navigate(target) {
  loadList(target, true).catch((error) => toast(error.message, 'error'));
}

function renderBreadcrumbs() {
  const pieces = path.split('/').filter(Boolean);
  const items = [`<button class="crumb ${pieces.length ? '' : 'is-current'}" data-crumb="">${escapeHtml(info.rootName || '共享文件')}</button>`];
  let current = '';
  pieces.forEach((piece, index) => {
    current = current ? `${current}/${piece}` : piece;
    items.push('<span class="crumb-sep">/</span>');
    items.push(`<button class="crumb ${index === pieces.length - 1 ? 'is-current' : ''}" data-crumb="${escapeAttr(current)}">${escapeHtml(piece)}</button>`);
  });
  $('#breadcrumbs').innerHTML = items.join('');
}

function renderFiles() {
  const filtered = entries.filter((entry) => !searchTerm || entry.name.toLowerCase().includes(searchTerm));
  const grid = $('#fileGrid');
  grid.classList.toggle('is-list', viewMode === 'list');
  grid.innerHTML = filtered.map(fileCard).join('');
  const hasEntries = entries.length > 0;
  const hint = $('.drop-hint');
  if (hint) hint.hidden = hasEntries;
  $('#emptyView').hidden = filtered.length > 0;
  if (!filtered.length && hasEntries) {
    $('#emptyView').querySelector('h3').textContent = '没有找到匹配的文件';
    $('#emptyView').querySelector('p').textContent = '换一个关键词，或者返回上级文件夹。';
  } else {
    $('#emptyView').querySelector('h3').textContent = '这个文件夹还是空的';
    $('#emptyView').querySelector('p').textContent = '拖入文件，或者创建一个新的文件夹。';
  }
  $('#summaryCount').textContent = String(entries.length);
  $('#summaryFiles').textContent = String(listData?.fileCount ?? 0);
  $('#summaryDirs').textContent = String(listData?.dirCount ?? 0);
  $('#summarySize').textContent = listData?.totalText || '0 B';
  updateSelectionUI();
}

function fileCard(entry) {
  const icon = iconForKind(entry.kind);
  const isSelected = selected.has(entry.name);
  const canDelete = !info.readOnly && !info.uploadOnly && !info.noDelete;
  const canRename = !info.readOnly && !info.noDelete;
  const meta = entry.isDir ? '文件夹' : (entry.sizeText || '0 B');
  const date = formatDate(entry.modified);
  return `
    <article class="file-card ${isSelected ? 'is-selected' : ''}" data-kind="${entry.kind}" data-name="${escapeAttr(entry.name)}">
      <label>
        <input class="file-check" type="checkbox" data-name="${escapeAttr(entry.name)}" ${isSelected ? 'checked' : ''} aria-label="选择 ${escapeAttr(entry.name)}">
        <span class="check-box"></span>
      </label>
      <span class="file-icon"><svg><use href="#${icon}"/></svg></span>
      <div class="file-name" title="${escapeAttr(entry.name)}">${escapeHtml(entry.name)}</div>
      <div class="file-meta"><span>${escapeHtml(meta)}</span><i></i><span>${escapeHtml(date)}</span></div>
      <div class="file-hover-actions">
        ${!entry.isDir && !info.uploadOnly ? `<button data-action="download" data-name="${escapeAttr(entry.name)}" title="下载"><svg><use href="#f-download"/></svg></button>` : ''}
        <button data-action="copy" data-name="${escapeAttr(entry.name)}" title="复制链接"><svg><use href="#f-copy"/></svg></button>
        ${canRename ? `<button data-action="rename" data-name="${escapeAttr(entry.name)}" title="重命名"><svg><use href="#f-edit"/></svg></button>` : ''}
        ${canDelete ? `<button data-action="delete" data-name="${escapeAttr(entry.name)}" title="删除"><svg><use href="#f-trash"/></svg></button>` : ''}
      </div>
      <button class="file-open" data-open="${escapeAttr(entry.name)}" data-is-dir="${entry.isDir ? '1' : '0'}" data-kind="${entry.kind}" aria-label="打开 ${escapeAttr(entry.name)}"></button>
    </article>`;
}

function openFile(name, kind) {
  if (info.uploadOnly) {
    toast('当前为仅上传模式，不能下载文件', 'error');
    return;
  }
  const url = `${location.origin}/raw/${encodePath(joinPath(path, name))}`;
  if (['image', 'video', 'audio', 'pdf', 'document', 'code'].includes(kind)) {
    window.open(url, '_blank', 'noopener');
  } else {
    downloadFile(name);
  }
}

function downloadFile(name) {
  if (info.uploadOnly) {
    toast('当前为仅上传模式，不能下载文件', 'error');
    return;
  }
  const url = `${location.origin}/download/${encodePath(joinPath(path, name))}`;
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
}

async function copyFileLink(name) {
  const entry = entries.find((item) => item.name === name);
  if (info.uploadOnly) {
    toast('仅上传模式不提供文件预览链接', 'error');
    return;
  }
  const url = entry?.isDir
    ? `${location.origin}${location.pathname}?path=${encodeURIComponent(joinPath(path, name))}`
    : `${location.origin}/raw/${encodePath(joinPath(path, name))}`;
  await copyText(url);
  toast('文件链接已复制', 'success');
}

async function newFolder() {
  if (info.readOnly) return;
  const name = await askPrompt({
    title: '新建文件夹',
    text: '为当前目录添加一个新的文件夹。',
    placeholder: '例如：项目资料',
    icon: 'f-plus',
  });
  if (!name) return;
  try {
    await api('/__api/mkdir', {
      method: 'POST',
      body: JSON.stringify({ path, name }),
    });
    toast('文件夹已创建', 'success');
    await loadList(path, false);
  } catch (error) {
    toast(error.message, 'error');
  }
}

async function renameItem(name) {
  if (info.readOnly || info.noDelete) return;
  const next = await askPrompt({
    title: '重命名',
    text: '输入新的名称，扩展名可以保留。',
    value: name,
    placeholder: name,
    icon: 'f-edit',
  });
  if (!next || next === name) return;
  try {
    await api('/__api/rename', {
      method: 'POST',
      body: JSON.stringify({ path, from: name, to: next }),
    });
    toast('名称已更新', 'success');
    await loadList(path, false);
  } catch (error) {
    toast(error.message, 'error');
  }
}

async function deleteItem(name) {
  if (!canDeleteFiles()) return;
  const ok = await askConfirm({
    title: '删除这个项目？',
    text: `“${name}” 将从共享目录中永久删除，此操作无法撤销。`,
    confirmText: '删除',
  });
  if (!ok) return;
  await deleteNames([name]);
}

async function deleteSelected() {
  if (!selected.size || !canDeleteFiles()) return;
  const names = Array.from(selected);
  const ok = await askConfirm({
    title: `删除 ${names.length} 个项目？`,
    text: '所选项目将从共享目录中永久删除，此操作无法撤销。',
    confirmText: `删除 ${names.length} 项`,
  });
  if (!ok) return;
  await deleteNames(names);
}

async function deleteNames(names) {
  try {
    await api('/__api/delete', {
      method: 'POST',
      body: JSON.stringify({ path, names }),
    });
    toast(`已删除 ${names.length} 个项目`, 'success');
    await loadList(path, false);
  } catch (error) {
    toast(error.message, 'error');
  }
}

function canDeleteFiles() {
  if (info.readOnly || info.uploadOnly || info.noDelete) {
    toast('当前共享策略不允许删除文件', 'error');
    return false;
  }
  return true;
}

function clearSelection() {
  selected.clear();
  $$('.file-check').forEach((checkbox) => { checkbox.checked = false; });
  $$('.file-card').forEach((card) => card.classList.remove('is-selected'));
  updateSelectionUI();
}

function updateSelectionUI() {
  const count = selected.size;
  $('#selectionInfo').textContent = count ? `已选择 ${count} 项` : '';
  $('#selectionBar').hidden = count === 0;
  $('#bulkDeleteBtn').hidden = count === 0 || info.readOnly || info.uploadOnly || info.noDelete;
  $('#selectedCount').textContent = String(count);
}

function bindDragEvents() {
  window.addEventListener('dragenter', (event) => {
    if (!hasFiles(event) || info.readOnly) return;
    event.preventDefault();
    dragDepth++;
    $('#dropOverlay').classList.add('is-active');
  });
  window.addEventListener('dragover', (event) => {
    if (!hasFiles(event) || info.readOnly) return;
    event.preventDefault();
  });
  window.addEventListener('dragleave', (event) => {
    if (info.readOnly) return;
    if (!event.relatedTarget) {
      dragDepth = 0;
      $('#dropOverlay').classList.remove('is-active');
      return;
    }
    if (!hasFiles(event)) return;
    dragDepth = Math.max(0, dragDepth - 1);
    if (!dragDepth) $('#dropOverlay').classList.remove('is-active');
  });
  window.addEventListener('drop', (event) => {
    if (!hasFiles(event) || info.readOnly) return;
    event.preventDefault();
    dragDepth = 0;
    $('#dropOverlay').classList.remove('is-active');
    uploadFiles(Array.from(event.dataTransfer.files || []));
  });
}

function hasFiles(event) {
  return Array.from(event.dataTransfer?.types || []).includes('Files');
}

async function uploadFiles(files) {
  if (!files.length) return;
  if (info.readOnly) {
    toast('当前共享目录处于只读模式', 'error');
    return;
  }
  uploadCancelled = false;
  const totalBytes = files.reduce((sum, file) => sum + file.size, 0);
  let completedBytes = 0;
  showUploadDock(true);

  for (let index = 0; index < files.length; index++) {
    if (uploadCancelled) break;
    const file = files[index];
    try {
      await uploadOne(file, index, files.length, completedBytes, totalBytes);
      completedBytes += file.size;
      setUploadProgress(completedBytes / Math.max(1, totalBytes), `${index + 1} / ${files.length} 已完成`);
    } catch (error) {
      if (error.name !== 'AbortError') {
        toast(`${file.name}：${error.message}`, 'error');
      }
      break;
    }
  }

  $('#uploadMark')?.classList.remove('is-spinning');
  if (uploadCancelled) {
    toast('上传已取消', '');
  } else {
    toast('上传完成，正在刷新目录', 'success');
    await loadList(path, false).catch((error) => toast(error.message, 'error'));
  }
  window.setTimeout(() => showUploadDock(false), 900);
}

function uploadOne(file, index, total, completedBytes, totalBytes) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    activeUpload = xhr;
    xhr.open('POST', `/__api/upload?path=${encodeURIComponent(path)}`);
    xhr.setRequestHeader('X-Luma-File', '1');
    xhr.upload.onprogress = (event) => {
      const current = completedBytes + (event.loaded || 0);
      const fraction = current / Math.max(1, totalBytes);
      $('#uploadTitle').textContent = total > 1 ? `正在上传 ${index + 1}/${total}` : '正在上传';
      $('#uploadDetail').textContent = `${file.name} · ${Math.round(fraction * 100)}% · ${humanBytes(current)} / ${humanBytes(totalBytes)}`;
      setUploadProgress(fraction, '');
    };
    xhr.onload = () => {
      activeUpload = null;
      let data = {};
      try { data = JSON.parse(xhr.responseText || '{}'); } catch { data = {}; }
      if (xhr.status >= 200 && xhr.status < 300) resolve(data);
      else reject(new Error(data.error || `上传失败（${xhr.status}）`));
    };
    xhr.onerror = () => {
      activeUpload = null;
      reject(new Error('网络连接中断'));
    };
    xhr.onabort = () => {
      activeUpload = null;
      const error = new Error('上传已取消');
      error.name = 'AbortError';
      reject(error);
    };
    const form = new FormData();
    form.append('file', file, file.name);
    xhr.send(form);
  });
}

function cancelUpload() {
  uploadCancelled = true;
  if (activeUpload) activeUpload.abort();
}

function showUploadDock(show) {
  const dock = $('#uploadDock');
  dock.hidden = !show;
  if (show) {
    $('#uploadMark').classList.add('is-spinning');
    $('#uploadTitle').textContent = '正在上传';
    $('#uploadDetail').textContent = '准备中…';
    setUploadProgress(0, '');
  }
}

function setUploadProgress(fraction, detail) {
  $('#uploadProgress').style.width = `${Math.max(0, Math.min(1, fraction)) * 100}%`;
  if (detail) $('#uploadDetail').textContent = detail;
}

function askPrompt(options) {
  $('#promptTitle').textContent = options.title;
  $('#promptText').textContent = options.text;
  $('#promptInput').value = options.value || '';
  $('#promptInput').placeholder = options.placeholder || '';
  $('#promptMark').innerHTML = `<svg><use href="#${options.icon || 'f-plus'}"/></svg>`;
  $('#promptModal').hidden = false;
  window.setTimeout(() => {
    $('#promptInput').focus();
    $('#promptInput').select();
  }, 30);
  return new Promise((resolve) => {
    promptResolver = resolve;
  });
}

function closePrompt(value) {
  $('#promptModal').hidden = true;
  if (promptResolver) {
    const resolve = promptResolver;
    promptResolver = null;
    resolve(typeof value === 'string' ? value.trim() : null);
  }
}

function askConfirm(options) {
  $('#confirmTitle').textContent = options.title;
  $('#confirmText').textContent = options.text;
  $('#confirmOk').textContent = options.confirmText || '确认';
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

async function api(url, options = {}) {
  const headers = { ...(options.headers || {}) };
  if (options.method && options.method !== 'GET') headers['X-Luma-File'] = '1';
  if (options.body && !(options.body instanceof FormData)) headers['Content-Type'] = 'application/json';
  const response = await fetch(url, { ...options, headers });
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
    window.setTimeout(() => el.remove(), 250);
  }, type === 'error' ? 6200 : 3600);
}

function iconForKind(kind) {
  const map = {
    folder: 'f-folder',
    image: 'f-image',
    video: 'f-video',
    audio: 'f-audio',
    archive: 'f-archive',
    pdf: 'f-pdf',
    document: 'f-document',
    code: 'f-code',
    package: 'f-package',
    file: 'f-file',
  };
  return map[kind] || 'f-file';
}

function joinPath(base, name) {
  return base ? `${base}/${name}` : name;
}

function encodePath(value) {
  return String(value)
    .split('/')
    .map((part) => encodeURIComponent(part))
    .join('/');
}

function formatDate(iso) {
  if (!iso) return '';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '';
  return date.toLocaleDateString('zh-CN', { month: 'short', day: 'numeric' });
}

function humanBytes(bytes) {
  if (!Number.isFinite(bytes) || bytes < 1) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let value = bytes;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index++;
  }
  return `${value >= 10 || index === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[index]}`;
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

