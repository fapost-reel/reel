<script setup lang="ts">
import type { Part, Span } from '../prose'
import ProseWords from './ProseWords.vue'

/**
 * A document to read. Its headings begin at `under` + 1, for the page has some above them. An address is
 * told by `leads`: what it opens, or nothing where it is only words.
 */
defineProps<{ parts: Part[]; under: number; leads: (to: string) => (() => void) | string | undefined }>()

const cellsOf = (row: Span[][], head: Span[][]) => head.map((_, i) => row[i] ?? [])
</script>

<!-- The project's own words: interpolated only, never markup. -->
<template>
    <template v-for="(p, i) in parts" :key="i">
        <component :is="'h' + Math.min(6, p.level + under)" v-if="p.kind === 'heading'" :class="'prose-' + p.level"><ProseWords :spans="p.spans" :leads="leads" /></component>
        <p v-else-if="p.kind === 'text'"><ProseWords :spans="p.spans" :leads="leads" /></p>
        <component :is="p.ordered ? 'ol' : 'ul'" v-else-if="p.kind === 'list'" :start="p.ordered && p.from !== 1 ? p.from : undefined">
            <li v-for="(item, n) in p.items" :key="n"><ProseWords :spans="item.spans" :leads="leads" /><Prose v-if="item.under.length" :parts="item.under" :under="under" :leads="leads" /></li>
        </component>
        <pre v-else-if="p.kind === 'code'" tabindex="0">{{ p.text }}</pre>
        <blockquote v-else-if="p.kind === 'quote'"><Prose :parts="p.under" :under="under" :leads="leads" /></blockquote>
        <div v-else-if="p.kind === 'table'" class="prose-table" tabindex="0">
            <table>
                <thead><tr><th v-for="(c, n) in p.head" :key="n" scope="col"><ProseWords :spans="c" :leads="leads" /></th></tr></thead>
                <tbody><tr v-for="(r, n) in p.rows" :key="n"><td v-for="(c, m) in cellsOf(r, p.head)" :key="m"><ProseWords :spans="c" :leads="leads" /></td></tr></tbody>
            </table>
        </div>
        <hr v-else />
    </template>
</template>
