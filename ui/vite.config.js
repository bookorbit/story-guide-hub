import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// One script, one stylesheet, and flat font assets written directly into the folder the Go program embeds and serves.
export default defineConfig({
  base: '/static/',
  // The icon and other files under /static are served by the Go program, not bundled.
  plugins: [vue({ features: { optionsAPI: false }, template: { transformAssetUrls: false } })],
  publicDir: false,
  build: {
    outDir: '../internal/web/static',
    emptyOutDir: false,
    cssCodeSplit: false,
    modulePreload: false,
    rolldownOptions: {
      input: 'src/main.js',
      output: {
        format: 'iife',
        entryFileNames: 'app.js',
        assetFileNames: (asset) => {
          const name = asset.names?.[0] ?? asset.name ?? ''
          return name.endsWith('.css') ? 'app.css' : '[name][extname]'
        },
      },
    },
  },
})
