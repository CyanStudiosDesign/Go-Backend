import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { randomBytes } from 'node:crypto';

const arch = process.arch === 'x64' ? 'amd64' : process.arch;
const candidate = path.resolve('dist', process.platform + '_' + arch);
const runtime = JSON.parse(execFileSync(path.join(candidate, 'cyan-setup'), ['--runtime-info'], { encoding: 'utf8' }));
const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'harbour-release-cli-'));
const previous = process.env.CYAN_PREVIOUS_RELEASE;
const next = process.env.CYAN_CANDIDATE_VERSION;
const email = 'release@example.com';
const password = randomBytes(24).toString('hex');
const env = { ...process.env, CYAN_ADMIN_PASSWORD: password, CYAN_STATE_DIR: path.join(directory, 'state') };
const client = path.join(directory, 'node_modules', 'cyanstudios', 'bin', 'index.js');
const project = path.join(directory, 'project');

function cyan(...args) {
  return execFileSync(process.execPath, [client, ...args, '--dir', project], { cwd: directory, env, encoding: 'utf8', timeout: 480000 });
}

async function request(route, status, options = {}) {
  const config = JSON.parse(fs.readFileSync(path.join(project, 'cyan.backend.json'), 'utf8'));
  const response = await fetch('http://127.0.0.1:' + config.server.port + route, {
    signal: AbortSignal.timeout(10000),
    ...options,
    // Use a fresh socket across CLI commands that restart the backend.
    headers: { ...options.headers, Connection: 'close' },
  });
  assert.equal(response.status, status, route);
  return response;
}

async function login(address = email, secret = password) {
  const response = await request('/auth/login', 200, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email: address, password: secret }),
  });
  return response.headers.get('set-cookie').split(';')[0];
}

try {
  assert.match(runtime.minimumCliVersion, /^\d+\.\d+\.\d+$/);
  execFileSync('npm', ['install', '--ignore-scripts', '--prefix', directory,
    'cyanstudios@' + runtime.minimumCliVersion], { stdio: 'inherit' });
  cyan('create', 'backend', '--backend-version', previous, '--admin-email', email);
  cyan('backend', 'start');
  const cookie = await login();
  const headers = { Cookie: cookie, 'Content-Type': 'application/json' };
  await request('/tables', 201, { headers, method: 'POST', body: JSON.stringify({
    name: 'release_notes', columns: [{name: 'message', type: 'TEXT'}],
  }) });
  await request('/api/release_notes', 201, {
    headers, method: 'POST', body: JSON.stringify({ message: 'Keep this record' }),
  });
  cyan('backend', 'upgrade', '--backend-version', next, '--binary-dir', candidate);
  const rows = await (await request('/api/release_notes', 200, { headers })).json();
  assert.equal(rows[0].message, 'Keep this record');
  const newPassword = randomBytes(24).toString('hex');
  const config = JSON.parse(fs.readFileSync(path.join(project, 'cyan.backend.json'), 'utf8'));
  const recoveryEnv = {
    ...env,
    GB_MODE: 'embedded',
    GB_DATA_DIR: path.join(project, 'data'),
    GB_PG_DATA_PATH: path.join(project, 'data', 'postgres'),
    GB_PG_RUNTIME_PATH: path.join(project, 'runtime', 'postgres'),
    GB_PG_PORT: String(config.database.port),
    GB_PG_DATABASE: config.database.name,
    GB_PG_USER: config.database.user,
    GB_ADMIN_PASSWORD: newPassword,
  };
  const setup = (...args) => JSON.parse(execFileSync(path.join(candidate, 'cyan-setup'),
    ['--reuse-postgres', ...args], { env: recoveryEnv, cwd: project, encoding: 'utf8' }));
  const [admin] = setup('--admin-action', 'list');
  const replacementEmail = 'recovered@example.com';
  setup('--admin-action', 'set-email', '--admin-id', String(admin.id), '--admin-email', replacementEmail);
  setup('--admin-action', 'reset-password', '--admin-id', String(admin.id));
  await request('/auth/me', 401, { headers });
  const recovered = await login(replacementEmail, newPassword);
  const audit = await (await request('/admin/sql', 200, {
    headers: { Cookie: recovered, 'Content-Type': 'application/json' },
    method: 'POST',
    body: JSON.stringify({ sql: "SELECT operation FROM cyan_audit WHERE table_name='admin_users' AND actor='host:cli' ORDER BY id" }),
  })).json();
  assert.deepEqual(audit.rows.map(row => row.operation), ['set-email', 'reset-password']);
  cyan('backend', 'stop');
  fs.rmSync(project, { recursive: true, force: true });
  cyan('create', 'backend', '--backend-version', next, '--binary-dir', candidate, '--admin-email', email);
  cyan('backend', 'start');
  await login();
  const dashboard = await (await request('/login', 200)).text();
  assert.match(dashboard, /_app\//);
  console.log('Published CLI verified upgrade, admin recovery and a fresh install.');
} finally {
  if (fs.existsSync(path.join(project, 'data', 'installation.json'))) {
    try { cyan('backend', 'stop'); }
    catch { console.error('Check runtime logs in ' + project); process.exitCode = 1; }
  }
  if (!process.exitCode) fs.rmSync(directory, { recursive: true, force: true });
}
