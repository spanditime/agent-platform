const tokenField = document.getElementById('admin-token');
const importField = document.getElementById('import-key');
const message = document.getElementById('message');
const keyStatus = document.getElementById('key-status');
const connectionStatus = document.getElementById('connection-status');
const generateButton = document.getElementById('generate');
const importButton = document.getElementById('import');
const connectButton = document.getElementById('connect');
const providerStatus = document.getElementById('provider-status');
const modelStatus = document.getElementById('model-status');

async function request(path, method = 'GET', body) {
  const token = tokenField.value.trim();
  if (!token) throw new Error('Enter the admin token first.');
  const response = await fetch(path, {
    method,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(body ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
    cache: 'no-store',
  });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || `HTTP ${response.status}`);
  return data;
}

async function refresh(clearMessage = true) {
  if (clearMessage) message.textContent = '';
  try {
    const key = await request('/v1/chatgpt/credential-key');
    keyStatus.textContent = key.configured
      ? `Configured (${key.source}). The key value is never shown here.`
      : key.source === 'none' ? 'Key storage is unavailable on this control plane.' : 'No usable key configured.';
    generateButton.disabled = key.configured || key.source !== 'control-plane';
    importButton.disabled = generateButton.disabled;
    connectButton.disabled = !key.configured;
    try {
      const connection = await request('/v1/chatgpt/connection');
      connectionStatus.textContent = connection.connected
        ? `Connected as ${connection.email}.`
        : 'Disconnected.';
    } catch (error) {
      connectionStatus.textContent = error.message === 'chatgpt_not_connected'
        ? 'No account connected.'
        : `Could not load connection: ${error.message}`;
    }
    const providers = await request('/v1/providers');
    providerStatus.textContent = providers.length ? providers.map(p => `${p.id}: ${p.baseUrl} (${p.enabled ? 'enabled' : 'disabled'})`).join('; ') : 'No API providers connected.';
    const models = await request('/v1/models');
    modelStatus.textContent = models.length ? models.map(m => `${m.id}: ${m.providerId}/${m.modelSlug}`).join('; ') : 'No models registered.';
  } catch (error) {
    message.textContent = error.message;
  }
}

async function configure(body) {
  message.textContent = '';
  try {
    await request('/v1/chatgpt/credential-key', 'POST', body);
    importField.value = '';
    await refresh(false);
    message.textContent = 'Credential key configured.';
  } catch (error) {
    message.textContent = error.message;
  }
}

document.getElementById('refresh').addEventListener('click', () => refresh());
generateButton.addEventListener('click', () => configure({ action: 'generate' }));
importButton.addEventListener('click', () => configure({ action: 'import', key: importField.value.trim() }));
connectButton.addEventListener('click', async () => {
  const popup = window.open('about:blank', '_blank');
  if (!popup) {
    message.textContent = 'Allow popups for this local page and try again.';
    return;
  }
  try {
    const data = await request('/v1/chatgpt/connect', 'POST');
    popup.location.href = data.authorizationUrl;
    message.textContent = 'Complete sign-in in the new tab, then load status here.';
  } catch (error) {
    popup.close();
    message.textContent = error.message;
  }
});
document.getElementById('add-provider').addEventListener('click', async () => {
  try {
    await request('/v1/providers', 'POST', {
      id: document.getElementById('provider-id').value.trim(),
      baseUrl: document.getElementById('provider-url').value.trim(),
      apiKey: document.getElementById('provider-key').value.trim(),
      enabled: true,
    });
    document.getElementById('provider-key').value = '';
    await refresh(false);
    message.textContent = 'API provider connected.';
  } catch (error) { message.textContent = error.message; }
});
document.getElementById('update-provider').addEventListener('click', async () => {
  try {
    const id = document.getElementById('provider-id').value.trim();
    await request(`/v1/providers/${encodeURIComponent(id)}`, 'PUT', {
      baseUrl: document.getElementById('provider-url').value.trim(),
      apiKey: document.getElementById('provider-key').value.trim(),
      enabled: true,
    });
    document.getElementById('provider-key').value = '';
    await refresh(false);
    message.textContent = 'API provider updated.';
  } catch (error) { message.textContent = error.message; }
});
document.getElementById('add-model').addEventListener('click', async () => {
  try {
    await request('/v1/models', 'POST', {
      id: document.getElementById('model-id').value.trim(),
      providerId: document.getElementById('model-provider').value.trim(),
      modelSlug: document.getElementById('model-slug').value.trim(),
      enabled: true,
    });
    await refresh(false);
    message.textContent = 'Model added to catalog.';
  } catch (error) { message.textContent = error.message; }
});
document.getElementById('save-mapping').addEventListener('click', async () => {
  try {
    const project = document.getElementById('project-id').value.trim();
    const kind = document.getElementById('workload-kind').value;
    const modelId = document.getElementById('mapping-model').value.trim();
    await request(`/v1/projects/${encodeURIComponent(project)}/models/${encodeURIComponent(kind)}`, 'PUT', { modelId });
    message.textContent = `${project}: ${kind} now uses ${modelId}.`;
  } catch (error) { message.textContent = error.message; }
});
