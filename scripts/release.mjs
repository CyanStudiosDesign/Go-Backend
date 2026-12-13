#!/usr/bin/env node
// Run after installing dashboard dependencies: node scripts/release.mjs [--all]
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, copyFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = fileURLToPath(new URL('../', import.meta.url));
const platforms = process.argv.includes('--all')
  ? ['darwin/amd64', 'darwin/arm64', 'linux/amd64', 'linux/arm64', 'windows/amd64']
  : [`${process.platform === 'win32' ? 'windows' : process.platform}/${process.arch === 'x64' ? 'amd64' : process.arch}`];
if (platforms.some(target => !/^(?:(darwin|linux)\/(amd64|arm64)|windows\/amd64)$/.test(target))) throw new Error('Supported release targets: macOS/Linux amd64/arm64 and Windows amd64.');
execFileSync('npm', ['run', 'build'], { cwd: path.join(root, 'dashboard'), stdio: 'inherit' });
// Keep a checkout buildable even before its dashboard has been compiled.
writeFileSync(path.join(root, 'web', 'dist', '.keep'), 'Build dashboard assets with npm run build inside dashboard/.\n');
const assets = path.join(root, 'dist', 'assets');
mkdirSync(assets, { recursive: true });
const checksums = [];
for (const target of platforms) {
  const [GOOS, GOARCH] = target.split('/');
  const directory = path.join(root, 'dist', `${GOOS}_${GOARCH}`);
  mkdirSync(directory, { recursive: true });
  for (const [name, entrypoint] of [['cyan-server', 'server'], ['cyan-setup', 'setup']]) {
    const output = path.join(directory, name + (GOOS === 'windows' ? '.exe' : ''));
    execFileSync('go', ['build', '-trimpath', '-o', output, `./cmd/${entrypoint}`], {
      cwd: root, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0', GOOS, GOARCH },
    });
    const asset = `${name}_${GOOS}_${GOARCH}${GOOS === 'windows' ? '.exe' : ''}`;
    copyFileSync(output, path.join(assets, asset));
    checksums.push(`${createHash('sha256').update(readFileSync(output)).digest('hex')}  ${asset}`);
  }
}
writeFileSync(path.join(assets, 'SHA256SUMS'), checksums.join('\n') + '\n');
console.log(`Release assets: ${assets}`);
