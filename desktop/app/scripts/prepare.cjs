// Build the same native engine and use the same editor in development and
// packaged apps. Keep Go modules and all generated files out of app.asar.
const {execFileSync} = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');

const app = path.resolve(__dirname, '..');
const root = path.resolve(app, '../..');
const engine = process.platform === 'win32' ? 'mdpress.exe' : 'mdpress';

function prepare() {
  const editor = path.join(root, 'desktop/macos/live-preview');
  const vendor = path.join(app, 'vendor');
  fs.mkdirSync(vendor, {recursive: true});
  for (const name of ['editor.bundle.js', 'look.css', 'alerts.css', 'editor.css', 'THIRD-PARTY-NOTICES.txt']) {
    fs.copyFileSync(path.join(editor, name), path.join(vendor, name));
  }
  fs.copyFileSync(path.join(root, 'internal/mermaid/assets/mermaid.min.js'), path.join(vendor, 'mermaid.min.js'));

  // The version in the CLI is the source of truth for desktop previews.
  const cli = fs.readFileSync(path.join(root, 'cmd/root.go'), 'utf8');
  const version = /^const defaultVersion = "([\w.+-]+)"/m.exec(cli)?.[1];
  if (!version) throw new Error('Could not read the mdPress version from cmd/root.go');
  const dest = path.join(app, 'engine', engine);
  fs.mkdirSync(path.dirname(dest), {recursive: true});
  execFileSync('go', [
    'build', '-mod=readonly', '-trimpath', '-ldflags', `-s -w -X github.com/yeasy/mdpress/cmd.Version=${version}`,
    '-o', dest, '.',
  ], {
    cwd: root,
    stdio: 'inherit',
    env: {
      ...process.env,
      CGO_ENABLED: '0',
      GOOS: process.platform === 'win32' ? 'windows' : process.platform,
      GOARCH: process.arch === 'x64' ? 'amd64' : process.arch,
    },
  });
  return version;
}

if (require.main === module) prepare();
module.exports = {app, root, prepare, engine};
