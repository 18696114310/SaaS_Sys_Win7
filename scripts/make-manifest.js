const fs = require('fs');
const path = require('path');
const crypto = require('crypto');

const version = (process.env.VERSION || '').trim();
if (!version) {
  console.error('[ERROR] VERSION 环境变量不能为空，例如 v0.2.0');
  process.exit(1);
}

const exePath = path.join('dist', 'saas-sys-win7.exe');
if (!fs.existsSync(exePath)) {
  console.error('[ERROR] 找不到 ' + exePath + '，请先构建');
  process.exit(1);
}

const buffer = fs.readFileSync(exePath);
const manifest = {
  version: version.replace(/^v/, ''),
  exe_name: 'saas-sys-win7.exe',
  sha256: crypto.createHash('sha256').update(buffer).digest('hex'),
  size: buffer.length,
  published_at: new Date().toISOString(),
  min_windows: 'Windows 7 SP1 x64',
  notes: (process.env.NOTES || '').trim() || ('Release ' + version),
  signature: ''
};

const outPath = path.join('dist', 'release-manifest.json');
fs.writeFileSync(outPath, JSON.stringify(manifest, null, 2) + '\n');
console.log('[OK] ' + outPath + ' version=' + manifest.version + ' sha256=' + manifest.sha256);
