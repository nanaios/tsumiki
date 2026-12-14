// Writes the release notes of a version to stdout: its section of
// CHANGELOG.md, how to install, and which file of the release is for which
// system. The release workflow passes them to `gh release create
// --notes-file ... --generate-notes`, so GitHub's list of merged pull
// requests follows them.
//
//   node scripts/release-notes.mjs <version>    (for example 0.2.0)
//
// Fails when CHANGELOG.md has no section for the version.
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const repo = 'nanaios/tsumiki';
const version = process.argv[2];
if (!version || !/^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(version)) {
  console.error('usage: node scripts/release-notes.mjs <version, like 1.2.3>');
  process.exit(2);
}

const changelog = readFileSync(fileURLToPath(new URL('../CHANGELOG.md', import.meta.url)), 'utf8').replace(/\r\n/g, '\n');
const lines = changelog.split('\n');
const start = lines.findIndex((l) => l.startsWith(`## [${version}]`));
if (start < 0) {
  console.error(`CHANGELOG.md has no section "## [${version}]"; write one before tagging v${version}.`);
  process.exit(1);
}
let end = lines.findIndex((l, i) => i > start && (l.startsWith('## [') || /^\[[^\]]+\]: /.test(l)));
if (end < 0) end = lines.length;
const section = lines.slice(start + 1, end).join('\n').trim();

const base = `https://github.com/${repo}/releases/download/v${version}`;
const file = (name) => `[\`${name}\`](${base}/${name})`;
// The archives come from the release workflow; the Claude Desktop extensions
// (.mcpb) are added by the Desktop extensions workflow a few minutes later.
const systems = [
  ['Windows (x64)', 'windows_amd64', '.zip'],
  ['Windows (Arm)', 'windows_arm64', '.zip'],
  ['macOS (Apple silicon)', 'darwin_arm64', '.tar.gz'],
  ['macOS (Intel)', 'darwin_amd64', '.tar.gz'],
  ['Linux (x64)', 'linux_amd64', '.tar.gz'],
  ['Linux (Arm)', 'linux_arm64', '.tar.gz'],
];

const notes = `${section}

## Install

**Claude Code plugin (recommended).** Run these in Claude Code; the plugin downloads the program of this release on first use:

\`\`\`
/plugin marketplace add ${repo}
/plugin install tsumiki@tsumiki
\`\`\`

To update an installed plugin: \`/plugin marketplace update tsumiki\`.

**Without the plugin.** Download the file for your system, unpack it and put \`tsumiki\` (\`tsumiki.exe\` on Windows) on your \`PATH\`. Then see the [README](https://github.com/${repo}#readme) for connecting Claude Code or another MCP client.

**Claude Desktop.** Download the \`.mcpb\` file for your system and open it with Claude Desktop (double-click it, or Settings > Extensions > Advanced settings > Install Extension…), then choose your mod's root folder in the extension's settings. That folder needs a Tsumiki workspace: run \`tsumiki init\` there once.

## Files

| System | Program | Claude Desktop extension |
| --- | --- | --- |
${systems.map(([system, target, ext]) => `| ${system} | ${file(`tsumiki_${version}_${target}${ext}`)} | ${file(`tsumiki_${version}_${target}.mcpb`)} |`).join('\n')}
| SHA-256 checksums | ${file('checksums.txt')} | |

Each archive holds the \`tsumiki\` program, \`LICENSE\`, \`README.md\`, \`README.ja.md\` and \`THIRD_PARTY_NOTICES.md\`; each extension holds the same files and its \`manifest.json\`. To check an archive, compare its SHA-256 with its line in \`checksums.txt\` (GitHub also shows the SHA-256 of every file, the extensions included, under Assets): \`sha256sum <file>\` (Linux), \`shasum -a 256 <file>\` (macOS) or \`Get-FileHash <file>\` (Windows PowerShell). The program is not signed: if macOS refuses to open it, run \`xattr -d com.apple.quarantine tsumiki\`.
`;
process.stdout.write(notes);
