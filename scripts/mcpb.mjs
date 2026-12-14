// Makes and checks the Claude Desktop extensions (.mcpb files) of a release.
// The workflow .github/workflows/mcpb.yml runs it; see mcpb/README.md.
//
//   node scripts/mcpb.mjs pack <version> <programs dir> <out dir>
//
//     <programs dir> holds the unpacked archives of the release, one folder
//     tsumiki_<version>_<os>_<arch>/ per system with the tsumiki program
//     (tsumiki.exe on Windows), LICENSE, README.md, README.ja.md and
//     THIRD_PARTY_NOTICES.md. For each of the six systems it writes
//     <out dir>/tsumiki_<version>_<os>_<arch>.mcpb with that folder's files
//     and mcpb/manifest.json, whose version, program path and platform it
//     fills in.
//
//   node scripts/mcpb.mjs check <file.mcpb>
//
//     Unpacks an extension of this system and starts its server the way
//     Claude Desktop does: the manifest's command, args and env, with
//     ${__dirname} and the mod folder filled in (a new workspace in a
//     temporary folder, and a temporary TSUMIKI_HOME). Then checks that the
//     server lists the manifest's tools and that a tool call reaches the
//     workspace, and stops the resident process it started.
//
// Packing and unpacking use the MCPB CLI (@anthropic-ai/mcpb), run with npx.
import { spawn, spawnSync } from 'node:child_process';
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';

const MCPB_CLI = '@anthropic-ai/mcpb@2.1.2';
const repoRoot = fileURLToPath(new URL('..', import.meta.url));

// The systems of the release archives, and the platform names of MCPB.
const targets = [
  ['windows', 'amd64', 'win32'],
  ['windows', 'arm64', 'win32'],
  ['darwin', 'amd64', 'darwin'],
  ['darwin', 'arm64', 'darwin'],
  ['linux', 'amd64', 'linux'],
  ['linux', 'arm64', 'linux'],
];
const docs = ['LICENSE', 'README.md', 'README.ja.md', 'THIRD_PARTY_NOTICES.md'];

function fail(msg) {
  throw new Error(msg);
}

function mcpb(...args) {
  // npx is npx.cmd on Windows, which only a shell can run.
  const win = process.platform === 'win32';
  const quoted = win ? args.map((a) => `"${a}"`) : args;
  const r = spawnSync(win ? 'npx.cmd' : 'npx', ['--yes', MCPB_CLI, ...quoted], { stdio: 'inherit', shell: win });
  if (r.status !== 0) fail(`mcpb ${args[0]} failed`);
}

function pack(version, from, out) {
  if (!/^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(version || '')) fail(`not a version: ${version}`);
  const template = JSON.parse(readFileSync(join(repoRoot, 'mcpb', 'manifest.json'), 'utf8'));
  mkdirSync(out, { recursive: true });
  const stages = mkdtempSync(join(tmpdir(), 'tsumiki-mcpb-'));
  try {
    for (const [os, arch, platform] of targets) {
      const name = `tsumiki_${version}_${os}_${arch}`;
      const src = join(from, name);
      const exe = os === 'windows' ? 'tsumiki.exe' : 'tsumiki';
      if (!existsSync(join(src, exe))) fail(`${join(src, exe)} is missing`);

      const stage = join(stages, name);
      mkdirSync(join(stage, 'server'), { recursive: true });
      copyFileSync(join(src, exe), join(stage, 'server', exe));
      chmodSync(join(stage, 'server', exe), 0o755); // kept in the .mcpb file
      for (const doc of docs) {
        if (!existsSync(join(src, doc))) fail(`${join(src, doc)} is missing`);
        copyFileSync(join(src, doc), join(stage, doc));
      }

      const manifest = structuredClone(template);
      manifest.version = version;
      manifest.server.entry_point = `server/${exe}`;
      manifest.server.mcp_config.command = `\${__dirname}/server/${exe}`;
      manifest.compatibility = { ...manifest.compatibility, platforms: [platform] };
      writeFileSync(join(stage, 'manifest.json'), JSON.stringify(manifest, null, 2) + '\n');

      mcpb('pack', stage, resolve(out, `${name}.mcpb`));
    }
  } finally {
    rmSync(stages, { recursive: true, force: true });
  }
}

// fill replaces the variables of mcp_config that the check needs.
function fill(s, vars) {
  return s.replace(/\$\{([^}]+)\}/g, (all, key) => {
    if (!(key in vars)) fail(`the check does not know the variable ${all}`);
    return vars[key];
  });
}

// run runs a program and fails when it fails.
function run(cmd, args, opts) {
  const r = spawnSync(cmd, args, { encoding: 'utf8', ...opts });
  if (r.status !== 0) fail(`${cmd} ${args.join(' ')} failed: ${r.error ?? ''}${r.stdout ?? ''}${r.stderr ?? ''}`);
  return r.stdout;
}

async function check(file) {
  const tmp = mkdtempSync(join(tmpdir(), 'tsumiki-mcpb-check-'));
  try {
    const dir = join(tmp, 'extension');
    mcpb('unpack', resolve(file), dir);
    const manifest = JSON.parse(readFileSync(join(dir, 'manifest.json'), 'utf8'));
    const platforms = manifest.compatibility?.platforms ?? [];
    if (!platforms.includes(process.platform)) fail(`${file} is for ${platforms.join(', ')}, not ${process.platform}`);

    const home = join(tmp, 'home');
    const mod = join(tmp, 'my mod'); // a space, as in many real folders
    mkdirSync(home);
    mkdirSync(mod);
    const env = { ...process.env, TSUMIKI_HOME: home };
    delete env.TSUMIKI_WORKSPACE;
    delete env.CLAUDE_PROJECT_DIR;

    const cfg = manifest.server.mcp_config;
    const vars = { __dirname: dir, 'user_config.workspace': mod };
    const command = fill(cfg.command, vars);
    const args = (cfg.args ?? []).map((a) => fill(a, vars));
    for (const [k, v] of Object.entries(cfg.env ?? {})) env[k] = fill(v, vars);

    const version = run(command, ['version'], { env }).trim();
    if (version !== `tsumiki ${manifest.version}`) fail(`the program says "${version}", the manifest has ${manifest.version}`);
    run(command, ['init', mod], { env });

    const want = manifest.tools.map((t) => t.name).sort();
    const { tools, list } = await talk(command, args, env, dir);
    const got = tools.map((t) => t.name).sort();
    if (got.join() !== want.join()) fail(`the server lists the tools ${got.join(', ')}; the manifest lists ${want.join(', ')}`);
    for (const t of manifest.tools) {
      const live = tools.find((x) => x.name === t.name);
      if (live.description !== t.description) fail(`the description of ${t.name} differs from the server's: ${live.description}`);
    }
    if (list.isError) fail(`model list failed: ${JSON.stringify(list.content)}`);
    console.log(`${file}: ${version}, ${got.length} tools, model list works in the chosen mod folder`);
  } finally {
    // Stop the resident process that the tool call started, then clean up.
    const mod = join(tmp, 'my mod');
    const dir = join(tmp, 'extension');
    const exe = join(dir, 'server', process.platform === 'win32' ? 'tsumiki.exe' : 'tsumiki');
    if (existsSync(join(mod, '.tsumiki')) && existsSync(exe)) {
      spawnSync(exe, ['stop'], { cwd: mod, env: { ...process.env, TSUMIKI_HOME: join(tmp, 'home') }, stdio: 'inherit' });
    }
    try {
      rmSync(tmp, { recursive: true, force: true, maxRetries: 5, retryDelay: 500 });
    } catch (err) {
      // Keep the check's own result; a leftover temporary folder is harmless.
      console.warn(`mcpb.mjs: could not remove ${tmp}: ${err.message}`);
    }
  }
}

// talk speaks MCP with the server on stdio: initialize, tools/list and the
// call model {action: list}. Then it closes the server's input, as Claude
// Desktop does to stop a server, and waits until the server has exited (on
// Windows its folder cannot be removed while it runs).
function talk(command, args, env, cwd) {
  return new Promise((resolvePromise, reject) => {
    const child = spawn(command, args, { env, cwd, stdio: ['pipe', 'pipe', 'inherit'] });
    let tools, result, failure;
    const stop = (err) => {
      failure ??= err;
      child.kill();
    };
    const timer = setTimeout(
      () => stop(new Error(result ? 'the server did not exit within 60 seconds of its input closing' : 'the server did not answer within 60 seconds')),
      60_000,
    );
    const send = (msg) => child.stdin.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n');
    createInterface({ input: child.stdout }).on('line', (line) => {
      let msg;
      try {
        msg = JSON.parse(line);
      } catch {
        return stop(new Error(`the server wrote something other than JSON to stdout: ${line}`));
      }
      if (msg.error) return stop(new Error(`the server answered request ${msg.id} with ${JSON.stringify(msg.error)}`));
      if (msg.id === 1) {
        send({ method: 'notifications/initialized' });
        send({ id: 2, method: 'tools/list' });
      } else if (msg.id === 2) {
        tools = msg.result.tools;
        send({ id: 3, method: 'tools/call', params: { name: 'model', arguments: { action: 'list' } } });
      } else if (msg.id === 3) {
        result = { tools, list: msg.result };
        child.stdin.end();
      }
    });
    child.on('error', (err) => {
      clearTimeout(timer);
      reject(err);
    });
    child.on('exit', (code) => {
      clearTimeout(timer);
      if (failure) reject(failure);
      else if (result) resolvePromise(result);
      else reject(new Error(`the server exited (${code}) before it answered`));
    });
    send({
      id: 1,
      method: 'initialize',
      params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'tsumiki-mcpb-check', version: '1' } },
    });
  });
}

const [cmd, ...rest] = process.argv.slice(2);
try {
  if (cmd === 'pack' && rest.length === 3) {
    pack(...rest);
  } else if (cmd === 'check' && rest.length === 1) {
    await check(rest[0]);
  } else {
    console.error('usage: node scripts/mcpb.mjs pack <version> <programs dir> <out dir>\n       node scripts/mcpb.mjs check <file.mcpb>');
    process.exitCode = 2;
  }
} catch (err) {
  console.error(`mcpb.mjs: ${err.message}`);
  process.exitCode = 1;
}
