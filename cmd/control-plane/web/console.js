'use strict';

let csrfToken = '';
let currentUser = '';
let authMode = '';

const $ = id => document.getElementById(id);
const message = $('message');

function show(id, visible) {
  $(id).classList.toggle('hidden', !visible);
}

function setMessage(text) {
  message.textContent = text || '';
}

function clearSecretInputs() {
  for (const id of ['setup-password', 'setup-secret', 'signin-password', 'current-password', 'new-password', 'reauth-password', 'import-key', 'provider-key', 'bot-forgejo-token', 'secret-value']) {
    const field = $(id);
    if (field) field.value = '';
  }
}

async function api(path, method = 'GET', body) {
  const headers = {};
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (method !== 'GET' && csrfToken) headers['X-CSRF-Token'] = csrfToken;
  const response = await fetch(path, {
    method,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
    cache: 'no-store',
  });
  let data = {};
  try { data = await response.json(); } catch (_) { data = {}; }
  if (!response.ok) {
    const error = new Error(data.error || `HTTP ${response.status}`);
    error.status = response.status;
    error.code = data.error || '';
    throw error;
  }
  return data;
}

function textList(element, items, render) {
  element.textContent = '';
  if (!items.length) {
    element.textContent = 'None.';
    return;
  }
  for (const item of items) {
    const line = document.createElement('div');
    line.textContent = render(item);
    element.appendChild(line);
  }
}

function showConsole() {
  show('setup-panel', false);
  show('signin-panel', false);
  show('change-password-panel', false);
  show('console-main', true);
  $('session-user').textContent = currentUser;
  $('session-mode').textContent = authMode;
  show('reauth-area', authMode === 'session');
}

async function initial() {
  try {
    const session = await api('/v1/admin/session');
    currentUser = session.username;
    authMode = session.authMode;
    csrfToken = session.csrfToken || '';
    if (session.mustChangePassword) {
      show('change-password-panel', true);
      return;
    }
    showConsole();
    await refresh();
  } catch (error) {
    if (error.status !== 401) {
      setMessage(error.message);
      return;
    }
    try {
      const bootstrap = await api('/v1/bootstrap/status');
      if (bootstrap.setupRequired) {
        show('setup-panel', true);
        show('setup-secret-row', bootstrap.bootstrapSecretRequired);
      } else {
        show('signin-panel', true);
      }
    } catch (bootstrapError) {
      setMessage(bootstrapError.message);
    }
  }
}

function renderSteps(steps, nextStep) {
  const container = $('setup-steps');
  container.textContent = '';
  $('next-step').textContent = nextStep;
  for (const step of steps) {
    const row = document.createElement('div');
    row.className = 'status';
    row.textContent = `${step.title}: ${step.status}${step.detail ? ' — ' + step.detail : ''}`;
    container.appendChild(row);
  }
}

async function refresh(clearMessage = true) {
  if (clearMessage) setMessage('');
  try {
    const setup = await api('/v1/setup-status');
    renderSteps(setup.steps, setup.nextStep);
  } catch (error) { setMessage(error.message); }

  try {
    const key = await api('/v1/chatgpt/credential-key');
    $('key-status').textContent = key.configured
      ? `Configured (${key.source}). The key value is never shown here.`
      : key.source === 'none' ? 'Key storage is unavailable on this control plane.' : 'No usable key configured.';
    $('generate-key').disabled = key.configured || key.source !== 'control-plane' || authMode !== 'session';
    $('import-key-submit').disabled = $('generate-key').disabled;
  } catch (error) { $('key-status').textContent = error.message; }

  try {
    const connection = await api('/v1/chatgpt/connection');
    $('chatgpt-status').textContent = connection.connected ? `Connected as ${connection.email}.` : 'Disconnected.';
  } catch (error) {
    $('chatgpt-status').textContent = error.code === 'chatgpt_not_connected' ? 'No account connected.' : error.message;
  }

  try {
    const providers = await api('/v1/providers');
    textList($('provider-list'), providers, p => `${p.id}: ${p.baseUrl} (${p.enabled ? 'enabled' : 'disabled'})`);
  } catch (error) { $('provider-list').textContent = error.message; }

  try {
    const models = await api('/v1/models');
    textList($('model-list'), models, m => `${m.id}: ${m.providerId}/${m.modelSlug} (${m.enabled ? 'enabled' : 'disabled'}, capabilities: ${(m.capabilities || []).length ? m.capabilities.join(', ') : 'unknown'}, revision ${m.revision}, capability revision ${m.capabilityRevision})`);
  } catch (error) { $('model-list').textContent = error.message; }

  try {
    const issues = await api('/v1/issues?status=open');
    textList($('issue-list'), issues, i => `${i.id}: [${i.kind}/${i.severity}] ${i.capability || i.issueKey} task=${i.taskId || '-'} job=${i.jobId || '-'} (${i.status})`);
  } catch (error) { $('issue-list').textContent = error.message; }

  try {
    const projects = await api('/v1/projects');
    textList($('project-list'), projects, p => `${p.id}: ${p.repositoryUrl} @ ${p.stableBranch}/${p.sourceRevision}`);
  } catch (error) { $('project-list').textContent = error.message; }

  try {
    const bots = await api('/v1/bots');
    textList($('bot-list'), bots, b => `${b.id}: project ${b.projectId}, Forgejo user ${b.forgejoUser}, ${b.state}, scopes [${(b.scopes || []).join(', ')}], branches ${b.branchPattern}${b.lastUsedAt ? ', last used ' + b.lastUsedAt : ''}`);
  } catch (error) { $('bot-list').textContent = error.message; }

  const secretProject = $('secret-project').value.trim();
  if (secretProject) {
    try {
      const secrets = await api(`/v1/projects/${encodeURIComponent(secretProject)}/secrets`);
      textList($('secret-list'), secrets, s => `${s.name} [${s.environment}]: ${s.state}, latest v${s.latestVersion}, backend ${s.backend}${s.lastUsedAt ? ', last used ' + s.lastUsedAt : ''}`);
    } catch (error) { $('secret-list').textContent = error.message; }
  }

  try {
    const workers = await api('/v1/workers');
    textList($('worker-list'), workers, w => `${w.id}: ${w.state} (${w.capabilities ? JSON.stringify(w.capabilities) : 'no capabilities'}${w.lastSeenAt ? ', last seen ' + w.lastSeenAt : ''})${w.sandboxLoginRequired ? ' — SANDBOX LOGIN REQUIRED: ' + (w.sandboxLoginMessage || 'sbx login') : ''}`);
    const requiring = workers.filter(w => w.sandboxLoginRequired);
    $('sandbox-login-panel').textContent = requiring.length
      ? `Sandbox login required for: ${requiring.map(w => `${w.id}${w.sandboxLoginMessage ? ' (' + w.sandboxLoginMessage + ')' : ''}`).join('; ')}`
      : 'No worker requires sandbox login.';
  } catch (error) { $('worker-list').textContent = error.message; }

  const queueProject = $('queue-project').value.trim();
  if (queueProject) {
    try {
      renderQueueBoard(await api(`/v1/projects/${encodeURIComponent(queueProject)}/queue`));
    } catch (error) { $('queue-board').textContent = error.message; }
  }
}

function renderQueueBoard(board) {
  const container = $('queue-board');
  container.textContent = '';
  if (!board.scanned) {
    container.textContent = 'Not scanned yet.';
    return;
  }
  const header = document.createElement('div');
  header.textContent = `Stable revision ${board.sourceRevision} (${board.scanStatus}): next eligible ${board.nextEligibleChange || 'none'} — ${board.reason || 'no reason reported'}`;
  container.appendChild(header);
  const blockers = document.createElement('div');
  blockers.textContent = `Open blockers (${board.blockers.length}): ` + (board.blockers.length ? board.blockers.map(b => `${b.id.slice(0, 8)} [${b.kind}] ${b.changeId || '-'}:${b.taskId || '-'} ${b.reason}`).join(' | ') : 'none');
  container.appendChild(blockers);
  for (const change of board.changes) {
    const row = document.createElement('div');
    row.className = 'status';
    const tasks = change.tasks.map(t => `${t.taskId}${t.checked ? '[x]' : '[ ]'} ${t.queueState || 'n/a'}${t.jobId ? ' job=' + t.jobId : ''}${t.reason ? ' (' + t.reason + ')' : ''}`).join('; ');
    const changeBlockers = change.blockers.map(b => `[${b.kind}] ${b.reason}${b.taskId ? ' @' + b.taskId : ''}`).join('; ');
    row.textContent = `${change.changeId} — plan ${change.planStatus}, ${change.delivered ? 'delivered' : 'active'}, ${change.readiness.eligible ? 'eligible' : 'blocked'}${change.readiness.reason ? ' (' + change.readiness.reason + ')' : ''}; tasks: ${tasks || 'none'}; blockers: ${changeBlockers || 'none'}`;
    container.appendChild(row);
  }
  const active = document.createElement('div');
  active.textContent = `Active jobs (${board.activeJobs.length}): ` + (board.activeJobs.length ? board.activeJobs.map(j => `${j.jobId} ${j.changeId}:${j.taskId} ${j.state} execution=${j.executionState} integration=${j.integrationState}`).join(' | ') : 'none');
  container.appendChild(active);
}

async function action(work, success) {
  setMessage('');
  try {
    await work();
    await refresh(false);
    clearSecretInputs();
    if (success) setMessage(success);
  } catch (error) {
    if (error.code === 'reauthentication_required') {
      setMessage('Confirm your password below before this sensitive change.');
    } else {
      setMessage(error.message);
    }
  }
}

$('setup-submit').addEventListener('click', () => action(async () => {
  const data = await api('/v1/bootstrap', 'POST', {
    username: $('setup-username').value.trim(),
    password: $('setup-password').value,
    bootstrapSecret: $('setup-secret').value,
  });
  csrfToken = data.csrfToken;
  currentUser = data.username;
  authMode = 'session';
  clearSecretInputs();
  showConsole();
}, 'Administrator created.'));
$('signin-submit').addEventListener('click', () => action(async () => {
  const data = await api('/v1/admin/sign-in', 'POST', {
    username: $('signin-username').value.trim(),
    password: $('signin-password').value,
  });
  csrfToken = data.csrfToken;
  currentUser = data.username;
  authMode = 'session';
  clearSecretInputs();
  if (data.mustChangePassword) {
    show('signin-panel', false);
    show('change-password-panel', true);
  } else {
    showConsole();
  }
}, ''));
$('change-password-submit').addEventListener('click', () => action(async () => {
  await api('/v1/admin/password', 'POST', {
    currentPassword: $('current-password').value,
    newPassword: $('new-password').value,
  });
  show('change-password-panel', false);
  showConsole();
}, 'Password changed.'));
$('signout').addEventListener('click', () => action(async () => {
  await api('/v1/admin/sign-out', 'POST', {});
  csrfToken = '';
  currentUser = '';
  show('console-main', false);
  show('signin-panel', true);
}, ''));
$('refresh').addEventListener('click', () => refresh());
$('reauth-submit').addEventListener('click', () => action(() => api('/v1/admin/reauth', 'POST', { password: $('reauth-password').value }), 'Password confirmed.'));
$('generate-key').addEventListener('click', () => action(() => api('/v1/chatgpt/credential-key', 'POST', { action: 'generate' }), 'Credential key generated.'));
$('import-key-submit').addEventListener('click', () => action(() => api('/v1/chatgpt/credential-key', 'POST', { action: 'import', key: $('import-key').value.trim() }), 'Credential key imported.'));
$('connect-chatgpt').addEventListener('click', async () => {
  setMessage('');
  try {
    const data = await api('/v1/chatgpt/connect', 'POST', {});
    window.open(data.authorizationUrl, '_blank');
    setMessage('Complete sign-in in the new tab, then refresh persisted state.');
  } catch (error) { setMessage(error.message); }
});
$('create-project').addEventListener('click', () => action(() => api('/v1/projects', 'POST', {
  id: $('project-id').value.trim(),
  repositoryUrl: $('project-repo').value.trim(),
  credentialRef: $('project-credential').value.trim(),
  stableBranch: $('project-branch').value.trim(),
  sourceRevision: $('project-revision').value.trim(),
}), 'Project registered.'));
$('save-mapping').addEventListener('click', () => action(() => api(`/v1/projects/${encodeURIComponent($('mapping-project').value.trim())}/models/${encodeURIComponent($('mapping-kind').value)}`, 'PUT', { modelId: $('mapping-model').value.trim() }), 'Mapping saved.'));
$('load-mappings').addEventListener('click', async () => {
  setMessage('');
  try {
    const items = await api(`/v1/projects/${encodeURIComponent($('mapping-project').value.trim())}/models`);
    textList($('mapping-list'), items, m => `${m.workloadKind}: ${m.modelId} (revision ${m.revision})`);
  } catch (error) { $('mapping-list').textContent = error.message; }
});
$('create-provider').addEventListener('click', () => action(() => api('/v1/providers', 'POST', {
  id: $('provider-id').value.trim(),
  baseUrl: $('provider-url').value.trim(),
  apiKey: $('provider-key').value.trim(),
  enabled: $('provider-enabled').checked,
}), 'Provider connected.'));
$('update-provider').addEventListener('click', () => action(() => api(`/v1/providers/${encodeURIComponent($('provider-id').value.trim())}`, 'PUT', {
  baseUrl: $('provider-url').value.trim(),
  apiKey: $('provider-key').value.trim(),
  enabled: $('provider-enabled').checked,
}), 'Provider updated.'));
function modelCapabilities() {
  return $('model-capabilities').value.split(',').map(value => value.trim()).filter(Boolean);
}
$('create-model').addEventListener('click', () => action(() => api('/v1/models', 'POST', {
  id: $('model-id').value.trim(),
  providerId: $('model-provider').value.trim(),
  modelSlug: $('model-slug').value.trim(),
  enabled: $('model-enabled').checked,
  capabilities: modelCapabilities(),
}), 'Model added.'));
$('update-model').addEventListener('click', () => action(() => api(`/v1/models/${encodeURIComponent($('model-id').value.trim())}`, 'PUT', {
  providerId: $('model-provider').value.trim(),
  modelSlug: $('model-slug').value.trim(),
  enabled: $('model-enabled').checked,
  capabilities: modelCapabilities(),
}), 'Model updated.'));
$('create-worker').addEventListener('click', () => action(async () => {
  const workerID = $('worker-id').value.trim();
  const data = await api('/v1/workers', 'POST', workerID ? { id: workerID } : {});
  $('worker-id').value = data.id;
  $('worker-once').textContent = JSON.stringify({ id: data.id, workerToken: data.workerToken });
  show('worker-once', true);
}, 'Pending worker created; write the one-time token to the worker token file.'));
for (const [id, state] of [['worker-pause', 'paused'], ['worker-active', 'active']]) {
  $(id).addEventListener('click', () => action(() => api(`/v1/workers/${encodeURIComponent($('worker-id').value.trim())}/${state}`, 'POST', {}), `Worker ${state}.`));
}
$('worker-rotate').addEventListener('click', () => action(async () => {
  const data = await api(`/v1/workers/${encodeURIComponent($('worker-id').value.trim())}/rotate`, 'POST', {});
  $('worker-once').textContent = JSON.stringify({ id: data.id, workerToken: data.workerToken });
  show('worker-once', true);
}, 'Worker token rotated.'));
$('worker-revoke').addEventListener('click', () => action(() => api(`/v1/workers/${encodeURIComponent($('worker-id').value.trim())}/revoked`, 'POST', {}), 'Worker revoked.'));
$('create-bot').addEventListener('click', () => action(async () => {
  const scopes = $('bot-scopes').value.split(',').map(value => value.trim()).filter(Boolean);
  const payload = {
    projectId: $('bot-project').value.trim(),
    forgejoUser: $('bot-forgejo-user').value.trim(),
    forgejoToken: $('bot-forgejo-token').value,
    scopes,
  };
  if ($('bot-id').value.trim()) payload.id = $('bot-id').value.trim();
  if ($('bot-branch-pattern').value.trim()) payload.branchPattern = $('bot-branch-pattern').value.trim();
  const data = await api('/v1/bots', 'POST', payload);
  $('bot-id').value = data.id;
  $('bot-once').textContent = JSON.stringify({ id: data.id, apiKey: data.apiKey, scopes: data.scopes, branchPattern: data.branchPattern });
  show('bot-once', true);
}, 'Bot created; copy the one-time API key.'));
$('load-bot').addEventListener('click', async () => {
  setMessage('');
  try {
    const bot = await api(`/v1/bots/${encodeURIComponent($('bot-id').value.trim())}`);
    $('bot-metadata').textContent = JSON.stringify(bot, null, 2);
  } catch (error) { $('bot-metadata').textContent = error.message; }
});
$('rotate-bot').addEventListener('click', () => action(async () => {
  const data = await api(`/v1/bots/${encodeURIComponent($('bot-id').value.trim())}/rotate`, 'POST', {});
  $('bot-once').textContent = JSON.stringify({ id: data.id, apiKey: data.apiKey, scopes: data.scopes });
  show('bot-once', true);
}, 'Bot key rotated; copy the one-time replacement key.'));
$('revoke-bot').addEventListener('click', () => action(() => api(`/v1/bots/${encodeURIComponent($('bot-id').value.trim())}/revoke`, 'POST', {}), 'Bot revoked.'));
$('load-bot-audit').addEventListener('click', async () => {
  setMessage('');
  try {
    const items = await api(`/v1/bots/${encodeURIComponent($('bot-id').value.trim())}/audit`);
    textList($('bot-audit'), items, a => `${a.createdAt}: ${a.action} ${a.target} — ${a.outcome}${a.revision ? ' (' + a.revision + ')' : ''}`);
  } catch (error) { $('bot-audit').textContent = error.message; }
});
function secretEnvironment() {
  const value = $('secret-environment').value.trim();
  return value || undefined;
}
$('create-secret').addEventListener('click', () => action(async () => {
  const payload = { name: $('secret-name').value.trim(), value: $('secret-value').value };
  const environment = secretEnvironment();
  if (environment) payload.environment = environment;
  await api(`/v1/projects/${encodeURIComponent($('secret-project').value.trim())}/secrets`, 'POST', payload);
}, 'Secret created; copy the value only to its approved external service.'));
$('rotate-secret').addEventListener('click', () => action(async () => {
  const payload = { value: $('secret-value').value };
  const environment = secretEnvironment();
  if (environment) payload.environment = environment;
  await api(`/v1/projects/${encodeURIComponent($('secret-project').value.trim())}/secrets/${encodeURIComponent($('secret-name').value.trim())}/rotate`, 'POST', payload);
}, 'Secret rotated to a new version.'));
$('revoke-secret').addEventListener('click', () => action(async () => {
  const payload = {};
  const environment = secretEnvironment();
  if (environment) payload.environment = environment;
  const version = Number($('secret-version').value.trim());
  if (Number.isInteger(version) && version > 0) payload.version = version;
  await api(`/v1/projects/${encodeURIComponent($('secret-project').value.trim())}/secrets/${encodeURIComponent($('secret-name').value.trim())}/revoke`, 'POST', payload);
}, 'Secret or version revoked; new grants are blocked immediately.'));
$('load-secret').addEventListener('click', async () => {
  setMessage('');
  try {
    const environment = secretEnvironment();
    const query = environment ? `?environment=${encodeURIComponent(environment)}` : '';
    const secret = await api(`/v1/projects/${encodeURIComponent($('secret-project').value.trim())}/secrets/${encodeURIComponent($('secret-name').value.trim())}${query}`);
    $('secret-metadata').textContent = JSON.stringify(secret, null, 2);
  } catch (error) { $('secret-metadata').textContent = error.message; }
});
$('load-secret-refs').addEventListener('click', async () => {
  setMessage('');
  try {
    const items = await api(`/v1/projects/${encodeURIComponent($('secret-project').value.trim())}/secret-references`);
    textList($('secret-ref-list'), items, r => `${r.roleId}: ${r.name} [${r.environment}] ${r.configured ? 'configured' : 'missing'} (${r.state}, v${r.latestVersion})`);
  } catch (error) { $('secret-ref-list').textContent = error.message; }
});
$('load-secret-grants').addEventListener('click', async () => {
  setMessage('');
  try {
    const items = await api(`/v1/projects/${encodeURIComponent($('secret-project').value.trim())}/secret-grants`);
    textList($('secret-grant-list'), items, g => `${g.createdAt}: ${g.name}[${g.environment}] v${g.version} ${g.purpose} job=${g.jobId} attempt=${g.attemptId} — ${g.status}, expires ${g.expiresAt}`);
  } catch (error) { $('secret-grant-list').textContent = error.message; }
});
$('scan-project').addEventListener('click', () => action(async () => {
  const revision = $('queue-revision').value.trim();
  const payload = revision ? { revision } : {};
  const data = await api(`/v1/projects/${encodeURIComponent($('queue-project').value.trim())}/scan`, 'POST', payload);
  renderQueueBoard(data.queue);
}, 'Stable branch scanned.'));
$('load-queue').addEventListener('click', async () => {
  setMessage('');
  try {
    renderQueueBoard(await api(`/v1/projects/${encodeURIComponent($('queue-project').value.trim())}/queue`));
  } catch (error) { $('queue-board').textContent = error.message; }
});
$('dispatch-queue').addEventListener('click', () => action(async () => {
  const data = await api(`/v1/projects/${encodeURIComponent($('queue-project').value.trim())}/queue/dispatch`, 'POST', {});
  renderQueueBoard(data.queue);
}, 'Eligible work evaluated.'));
function manualProject() {
  return encodeURIComponent($('manual-project').value.trim());
}
function showManualCredentialOnce(data) {
  $('manual-credential-once').textContent = JSON.stringify({ id: data.id, projectId: data.projectId, state: data.state, token: data.token }, null, 2);
  show('manual-credential-once', true);
}
$('create-manual-credential').addEventListener('click', () => action(async () => {
  const data = await api(`/v1/projects/${manualProject()}/manual-credentials`, 'POST', { name: $('manual-name').value.trim() });
  $('manual-name').value = '';
  $('manual-credential-id').value = data.id;
  showManualCredentialOnce(data);
}, 'Manual credential created; copy the token once into a private credential file.'));
$('load-manual-credentials').addEventListener('click', async () => {
  setMessage('');
  try {
    const items = await api(`/v1/projects/${manualProject()}/manual-credentials`);
    textList($('manual-credential-list'), items, c => `${c.id} ${c.name || '(unnamed)'} [${c.state}] created ${c.createdAt}`);
  } catch (error) { $('manual-credential-list').textContent = error.message; }
});
$('rotate-manual-credential').addEventListener('click', () => action(async () => {
  const data = await api(`/v1/manual-credentials/${encodeURIComponent($('manual-credential-id').value.trim())}/rotate`, 'POST', {});
  showManualCredentialOnce(data);
}, 'Manual credential rotated; the old token is rejected immediately.'));
$('revoke-manual-credential').addEventListener('click', () => action(async () => {
  await api(`/v1/manual-credentials/${encodeURIComponent($('manual-credential-id').value.trim())}/revoke`, 'POST', {});
  $('manual-credential-id').value = '';
  show('manual-credential-once', false);
}, 'Manual credential revoked.'));
$('save-manual-connection').addEventListener('click', () => action(async () => {
  const payload = { connectionMode: $('manual-connection-mode').value };
  if (payload.connectionMode === 'separate') {
    payload.providerId = $('manual-provider').value.trim();
    payload.modelId = $('manual-model').value.trim();
  }
  const data = await api(`/v1/projects/${manualProject()}/manual-connection`, 'PUT', payload);
  $('manual-connection').textContent = JSON.stringify(data, null, 2);
}, 'Manual connection selection saved.'));
$('load-manual-connection').addEventListener('click', async () => {
  setMessage('');
  try {
    $('manual-connection').textContent = JSON.stringify(await api(`/v1/projects/${manualProject()}/manual-connection`), null, 2);
  } catch (error) { $('manual-connection').textContent = error.message; }
});
let sandboxLoginPoll = null;
function renderSandboxLogin(data) {
  const output = $('sandbox-login-output');
  if (!data || !data.login) {
    const state = data && data.sandboxLoginRequired ? `Worker requires sandbox login: ${data.sandboxLoginMessage || 'sbx login'}` : 'No active sandbox login request.';
    output.textContent = state;
    return;
  }
  const login = data.login;
  const lines = [`Status: ${login.status}`];
  if (login.userCode) lines.push(`One-time code: ${login.userCode}`);
  if (login.loginUrl) lines.push(`Sign-in URL: ${login.loginUrl}`);
  if (login.message) lines.push(`Message: ${login.message}`);
  if (data.sandboxLoginRequired) lines.push(`Worker still requires sandbox login: ${data.sandboxLoginMessage || ''}`);
  output.textContent = lines.join('\n');
}
async function pollSandboxLogin(workerId) {
  try {
    const data = await api(`/v1/workers/${encodeURIComponent(workerId)}/sandbox-login`);
    renderSandboxLogin(data);
    const status = data.login && data.login.status;
    if (status === 'requested' || status === 'starting' || status === 'awaiting') {
      sandboxLoginPoll = setTimeout(() => pollSandboxLogin(workerId), 2000);
    } else if (status) {
      await refresh(false);
    }
  } catch (error) { $('sandbox-login-output').textContent = error.message; }
}
$('start-sandbox-login').addEventListener('click', () => action(async () => {
  const workerId = $('worker-id').value.trim();
  if (!workerId) throw new Error('worker UUID required');
  if (sandboxLoginPoll) { clearTimeout(sandboxLoginPoll); sandboxLoginPoll = null; }
  const data = await api(`/v1/workers/${encodeURIComponent(workerId)}/sandbox-login`, 'POST', {});
  renderSandboxLogin({ login: data.login, sandboxLoginRequired: true });
  pollSandboxLogin(workerId);
}, 'Sandbox login started; complete the Docker sign-in in your browser.'));
$('check-sandbox-login').addEventListener('click', async () => {
  setMessage('');
  const workerId = $('worker-id').value.trim();
  if (!workerId) { $('sandbox-login-output').textContent = 'worker UUID required'; return; }
  try {
    renderSandboxLogin(await api(`/v1/workers/${encodeURIComponent(workerId)}/sandbox-login`));
  } catch (error) { $('sandbox-login-output').textContent = error.message; }
});
$('resolve-blocker').addEventListener('click', () => action(async () => {
  await api(`/v1/projects/${encodeURIComponent($('queue-project').value.trim())}/blockers/${encodeURIComponent($('blocker-id').value.trim())}/resolve`, 'POST', {
    resolution: $('blocker-resolution').value.trim(),
  });
  $('blocker-id').value = '';
  $('blocker-resolution').value = '';
}, 'Blocker resolved; rescan to re-evaluate readiness.'));

initial();
