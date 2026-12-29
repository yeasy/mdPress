const {execFileSync} = require('node:child_process');
const {createHash} = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const asar = require('@electron/asar');
const {build} = require('electron-builder');
const {app, root, prepare, engine} = require('./prepare.cjs');

// Place the notices alongside the executable, readable without ASAR tools.
function copyLicenses() {
  const licenses = path.join(app, 'licenses');
  fs.mkdirSync(licenses, {recursive: true});
  function copy(file, name = path.basename(file)) {
    fs.copyFileSync(path.join(root, file), path.join(licenses, name));
  }
  for (const name of fs.readdirSync(root).filter(name => name.startsWith('LICENSE'))) copy(name);
  for (const name of fs.readdirSync(path.join(root, 'internal/pdf/fonts'))) {
    if (name.startsWith('OFL-')) copy('internal/pdf/fonts/' + name);
  }
  copy('internal/mermaid/assets/LICENSE', 'Mermaid.txt');
  copy('desktop/app/vendor/THIRD-PARTY-NOTICES.txt');
  copy('desktop/app/node_modules/electron/dist/LICENSE', 'Electron.txt');
  copy('desktop/app/node_modules/electron/dist/LICENSES.chromium.html');
}

// electron-builder merges package.json automatically and concatenates resource
// lists. Repeating the config schedules concurrent writes to the same .exe.
function checkResources({packager}) {
  const engines = packager.config.extraResources.filter(item => item.to === 'engine');
  if (engines.length !== 1) throw new Error('Expected one copy of the mdPress engine');
}

async function checkPackage({appOutDir, packager}) {
  const resources = packager.getResourcesDir(appOutDir);
  // electron-builder keeps the development launcher when electronDist
  // points at an unpacked Electron installation.
  fs.rmSync(path.join(resources, 'default_app.asar'), {force: true});
  const archive = path.join(resources, 'app.asar');
  for (const name of ['index.html', 'main.cjs', 'preload.cjs', 'recents.cjs', 'vendor/editor.bundle.js',
    'vendor/look.css', 'vendor/alerts.css', 'vendor/editor.css']) {
    asar.statFile(archive, name);
  }
  for (const name of ['LICENSE', 'LICENSE-PDFIUM.txt', 'LICENSE-SQLITE.txt', 'THIRD-PARTY-NOTICES.txt']) {
    fs.accessSync(path.join(resources, 'licenses', name));
  }
  const cli = path.join(resources, 'engine', engine);
  const info = JSON.parse(execFileSync(cli, ['version', '--json'], {encoding: 'utf8'}));
  if (info.version !== packager.appInfo.version) throw new Error('Desktop and engine versions differ');
}

async function main() {
  const version = prepare();
  // Electron's installer verifies the native binary against the checksums
  // shipped in its npm package, whose integrity is pinned by package-lock.
  require('electron');
  copyLicenses();
  const files = await build({
    projectDir: app,
    publish: 'never',
    config: {extraMetadata: {version}, beforePack: checkResources, afterPack: checkPackage},
  });
  const installers = files.filter(file => /\.(dmg|AppImage|exe|deb)$/.test(file));
  const required = {win32: ['.exe'], darwin: ['.dmg'], linux: ['.AppImage', '.deb']};
  for (const extension of required[process.platform]) {
    if (!installers.some(file => file.endsWith(extension))) throw new Error('Missing installer ' + extension);
  }
  for (const file of installers) {
    const hash = createHash('sha256');
    for await (const chunk of fs.createReadStream(file)) hash.update(chunk);
    fs.writeFileSync(file + '.sha256', `${hash.digest('hex')}  ${path.basename(file)}\n`);
  }
}

main().catch(err => {
  console.error(err);
  process.exitCode = 1;
  // Match the builder CLI. A child process finishing can reset exitCode.
  process.on('exit', () => { process.exitCode = 1; });
});
