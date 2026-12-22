/// <reference types="vitest/config" />
import vue from '@vitejs/plugin-vue'
import { readFileSync } from 'node:fs'
import { defineConfig, type Plugin } from 'vite'

// The folder is emptied by each build, and Go needs the placeholder to embed it without one.
const placeholder: Plugin = {
    name: 'reel-placeholder',
    generateBundle() {
        this.emitFile({ type: 'asset', fileName: '.gitkeep', source: '' })
    },
}

// The fonts' licence (OFL) asks to go wherever they go.
const licences: Plugin = {
    name: 'reel-font-licences',
    generateBundle() {
        for (const font of ['roboto-condensed', 'roboto-mono']) {
            const source = readFileSync(new URL(`./node_modules/@fontsource-variable/${font}/LICENSE`, import.meta.url), 'utf8')
            this.emitFile({ type: 'asset', fileName: `assets/${font}-LICENSE.txt`, source })
        }
    },
}

export default defineConfig({
    base: '/build/',
    publicDir: false,
    plugins: [vue(), placeholder, licences],
    build: {
        outDir: 'dist',
        manifest: 'manifest.json',
        // The page's policy allows no font from a data: address, so none is written into the CSS.
        assetsInlineLimit: 0,
        rollupOptions: { input: 'resources/js/app.ts' },
    },
    test: {
        environment: 'happy-dom',
        // Without it a test that reads a stylesheet gets an empty one.
        css: true,
        include: ['resources/js/**/*.test.ts'],
    },
})
