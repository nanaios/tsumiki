import { defineConfig, type Plugin } from 'vite';

// The in-chat viewer (an MCP App, src/viewer): one self-contained HTML file,
// because the host loads it from the MCP server as text into a sandbox with
// no network. `npm run build` runs this after the editor's build and writes
// viewer.html next to the editor in the Go embed folder (the Go side reads
// it with webui.Viewer; the editor's HTTP server does not serve it).

/** Puts the built script and styles into the HTML and drops their files. */
function inlineAssets(): Plugin {
  return {
    name: 'tsumiki-inline-assets',
    apply: 'build',
    enforce: 'post',
    generateBundle(_options, bundle) {
      const page = bundle['viewer.html'];
      if (!page || page.type !== 'asset') {
        this.error('viewer.html is missing from the build');
        return;
      }
      const used = new Set<string>();
      const file = (href: string) => {
        const name = href.replace(/^\.?\//, '');
        const out = bundle[name];
        if (!out) this.error(`viewer.html refers to ${href}, which the build did not write`);
        used.add(name);
        return out;
      };
      let html = String(page.source);
      // A function replacement keeps "$" in the code as it is.
      html = html.replace(/<script\b[^>]*\bsrc="([^"]+)"[^>]*><\/script>/g, (_tag, src: string) => {
        const out = file(src);
        if (out.type !== 'chunk') this.error(`${src} is not a script`);
        const code = out.type === 'chunk' ? out.code : '';
        return `<script type="module">${code.replace(/<\/(script)/gi, '<\\/$1')}</script>`;
      }).replace(/<link\b[^>]*\brel="stylesheet"[^>]*\bhref="([^"]+)"[^>]*>/g, (_tag, href: string) => {
        const out = file(href);
        const css = out.type === 'asset' ? String(out.source) : '';
        return `<style>${css.replace(/<\/(style)/gi, '<\\/$1')}</style>`;
      });
      if (/<link\b[^>]*\brel="modulepreload"/.test(html)) this.error('viewer.html still preloads modules');
      for (const name of used) delete bundle[name];
      const rest = Object.keys(bundle).filter((n) => n !== 'viewer.html');
      if (rest.length > 0) this.error(`the viewer build wrote more than one file: ${rest.join(', ')}`);
      page.source = html;
    },
  };
}

export default defineConfig({
  plugins: [inlineAssets()],
  base: '/',
  build: {
    outDir: '../internal/webui/ui/dist',
    emptyOutDir: false,
    target: 'es2022',
    modulePreload: false,
    cssCodeSplit: false,
    assetsInlineLimit: Number.MAX_SAFE_INTEGER,
    chunkSizeWarningLimit: 2000,
    rollupOptions: {
      input: 'viewer.html',
      output: { codeSplitting: false },
    },
  },
});
