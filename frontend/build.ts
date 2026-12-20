const esbuild = require('esbuild')
const tsPaths = require("esbuild-ts-paths")
const fs = require('fs')
const { execSync, spawn } = require('child_process')

const args = process.argv.slice(2)
const watch = args.includes('--watch')

const path = require('path')

const CJK = new RegExp('[\\u4e00-\\u9fff]')

const SKIP_NAMES = ['node_modules', 'locales']

// Text belongs in locales/, reachable through t(). A literal here would render
// the same in every language and nothing else would notice.
function findHardcodedText(dir: string, found: string[] = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (SKIP_NAMES.includes(entry.name)) continue
    if (entry.isDirectory()) {
      findHardcodedText(full, found)
      continue
    }
    if (!/\.(tsx?|js)$/.test(entry.name)) continue
    fs.readFileSync(full, 'utf8')
      .split('\n')
      .forEach((line: string, i: number) => {
        const code = line.replace(/\/\*.*?\*\//g, '')
        if (/^\s*(\/\/|\*)/.test(code)) return
        if (CJK.test(code)) found.push(`${full}:${i + 1}  ${line.trim()}`)
      })
  }
  return found
}

async function build() {
  const hardcoded = findHardcodedText('.')
  if (hardcoded.length) {
    console.error('Hardcoded text outside locales/:')
    hardcoded.forEach(line => console.error('  ' + line))
    process.exit(1)
  }

  if (watch) {
    // For watch: Run tsc --watch --noEmit in background (logs errors but doesn't fail)
    console.log('Starting type checking in watch mode...');
    const tscProcess = spawn('npx', ['tsc', '--watch', '--noEmit']);
    tscProcess.stdout.on('data', (data: any) => console.log(data.toString().trim()));
    tscProcess.stderr.on('data', (data: any) => console.error(data.toString().trim()));
    tscProcess.on('error', (error: any) => console.error('Type checker failed to start:', error));
    // Note: This process will exit when the main script exits (e.g., Ctrl+C)
  } else {
    // For non-watch: Run tsc --noEmit sync and fail build on errors
    try {
      console.log('Checking types...');
      execSync('npx tsc --noEmit', { stdio: 'inherit' });  // Inherit stdio to log directly
      console.log('Types OK');
    } catch (error) {
      console.error('Type checking failed—aborting build');
      process.exit(1);
    }
  }

  // Keep Monaco out of the initial reader bundle, including its worker and
  // icons. These names are covered by static/files.go's existing embed globs.
  const monaco = await esbuild.build({
    entryPoints: {
      'mw-monaco': 'entrypoints/monaco-core.ts',
      'mw-monaco-worker': 'node_modules/monaco-editor/esm/vs/editor/editor.worker.js',
    },
    outdir: '../static',
    bundle: true,
    minify: true,
    format: 'esm',
    loader: { '.ttf': 'file' },
    assetNames: 'fonts/mw-monaco-[name]',
    banner: { js: '/*! ' + fs.readFileSync('node_modules/monaco-editor/LICENSE', 'utf8') + ' */' },
    metafile: true,
  })
  const editorBytes = Object.values<{bytes: number}>(monaco.metafile.outputs).reduce((sum, entry) => sum + entry.bytes, 0)
  console.log('Lazy editor assets:', editorBytes, 'bytes')
  if (editorBytes > 5 * 1024 * 1024) throw new Error('Editor assets exceed the 5 MiB budget')

  const baseConfigJS = {
    entryPoints: { app: 'index.tsx' },
    outdir: '../static',
    // ES modules let rarely used screens (console, diff view, graph, code
    // highlighting) load on demand as separate chunks instead of riding in the
    // bundle every page downloads.
    format: 'esm',
    splitting: true,
    chunkNames: 'chunks/[name]-[hash]',
    target: ['es2020'],
    bundle: true,
    minify: true,
    sourcemap: true,
    plugins: [
      tsPaths('./tsconfig.json')
    ].filter(Boolean)
  }

  if (watch) {
    const createWatchLogger = (type: string) => ({
      onRebuild(error: any, result: any) {
        if (error) console.log(`Rebuild failed for ${type}`, error)
        else console.log(`Rebuild succeeded for ${type}`, result)
      },
    })

    esbuild.build(Object.assign(baseConfigJS, { watch: createWatchLogger('JS'), minify: false }))
  } else {
    console.log('Building JS...')
    fs.rmSync('../static/chunks', { recursive: true, force: true })
    await esbuild.build(baseConfigJS)
    console.log('Building CSS...')
  }
}

fs.copyFileSync('./node_modules/highlight.js/styles/github.css', '../static/highlight.js.css');

build()
