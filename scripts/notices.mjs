// Generates THIRD_PARTY_NOTICES.md: the licenses of the Go modules linked
// into the tsumiki binary and of the npm packages bundled into the editor.
// Run from the repository root after `npm ci` in web/:
//   node scripts/notices.mjs
import { execFileSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const root = process.cwd();

function licenseFile(dir) {
  if (!existsSync(dir)) return null;
  const name = readdirSync(dir).find((f) => /^(licen[cs]e|copying)(\.(md|txt))?$/i.test(f));
  return name ? join(dir, name) : null;
}

// Go modules in the dependency graph of the binary.
const goList = execFileSync('go', ['list', '-deps', '-f', '{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}', './cmd/tsumiki'], {
  cwd: root,
  encoding: 'utf8',
});
const goMods = new Map();
for (const line of goList.split('\n')) {
  const [path, version, ...dir] = line.trim().split(' ');
  if (!path || !version || path === 'github.com/nanaios/tsumiki') continue;
  goMods.set(path, { version, dir: dir.join(' ') });
}

// npm packages whose code ends up in the editor bundle.
const npmPkgs = ['three', 'svelte', 'clsx', 'esm-env', 'devalue'];

let out = '# Third-party notices\n\n';
out += 'Tsumiki includes the following third-party software. Their licenses follow.\n\n';
out += '## Go modules (linked into the tsumiki binary)\n\n';
for (const [path, { version, dir }] of [...goMods].sort()) {
  const f = licenseFile(dir);
  out += `### ${path} ${version}\n\n`;
  out += f ? '```\n' + readFileSync(f, 'utf8').trim() + '\n```\n\n' : '(license file not found)\n\n';
}
out += '## npm packages (bundled into the web editor)\n\n';
for (const name of npmPkgs) {
  const dir = join(root, 'web', 'node_modules', name);
  if (!existsSync(dir)) continue;
  const version = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8')).version;
  const f = licenseFile(dir);
  out += `### ${name} ${version}\n\n`;
  out += f ? '```\n' + readFileSync(f, 'utf8').trim() + '\n```\n\n' : '(license file not found)\n\n';
}
writeFileSync(join(root, 'THIRD_PARTY_NOTICES.md'), out);
console.log(`wrote THIRD_PARTY_NOTICES.md (${goMods.size} Go modules, ${npmPkgs.length} npm packages)`);
